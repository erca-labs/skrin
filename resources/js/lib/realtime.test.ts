import { afterEach, beforeEach, describe, expect, test, vi } from 'vite-plus/test';

import { getClientId, isOwnOrigin, RealtimeClient, type RealtimeMessage, setClientIdForTesting } from '@/lib/realtime';

class FakeWebSocket {
    static instances: FakeWebSocket[] = [];
    readonly url: string;
    readyState = 0; // CONNECTING
    sent: string[] = [];
    closed = false;

    onopen: ((ev: Event) => void) | null = null;
    onmessage: ((ev: MessageEvent) => void) | null = null;
    onerror: ((ev: Event) => void) | null = null;
    onclose: ((ev: CloseEvent) => void) | null = null;

    constructor(url: string) {
        this.url = url;
        FakeWebSocket.instances.push(this);
    }

    open(): void {
        this.readyState = 1; // OPEN
        this.onopen?.(new Event('open'));
    }

    receive(msg: RealtimeMessage): void {
        this.onmessage?.(new MessageEvent('message', { data: JSON.stringify(msg) }));
    }

    send(data: string): void {
        this.sent.push(data);
    }

    close(): void {
        if (this.closed) {
            return;
        }
        this.closed = true;
        this.readyState = 3; // CLOSED
        this.onclose?.(new Event('close') as CloseEvent);
    }
}

describe('RealtimeClient', () => {
    beforeEach(() => {
        vi.useFakeTimers();
        FakeWebSocket.instances = [];
    });

    afterEach(() => {
        vi.useRealTimers();
    });

    test('reconnects with exponential backoff and sends cursor params', () => {
        const resyncs: string[] = [];
        const client = new RealtimeClient({
            path: '/ws',
            initialBackoffMs: 100,
            maxBackoffMs: 400,
            heartbeatMs: 1_000,
            pongTimeoutMs: 250,
            webSocketFactory: (url) => new FakeWebSocket(url) as unknown as WebSocket,
        });
        client.onResync((reason) => resyncs.push(reason));
        client.start();

        expect(FakeWebSocket.instances).toHaveLength(1);
        const ws1 = FakeWebSocket.instances[0];
        ws1.open();
        ws1.receive({ type: 'hello', seq: 5, server_id: 'srv-1', payload: { resync: false } });
        ws1.receive({ type: 'engine.status', seq: 7, payload: { engine_running: true } });

        // Drop connection -> reconnects after 100ms carrying since=7&server=srv-1.
        ws1.close();
        vi.advanceTimersByTime(99);
        expect(FakeWebSocket.instances).toHaveLength(1);
        vi.advanceTimersByTime(1);
        expect(FakeWebSocket.instances).toHaveLength(2);
        expect(FakeWebSocket.instances[1].url).toContain('since=7');
        expect(FakeWebSocket.instances[1].url).toContain('server=srv-1');

        // Drop again without opening -> backoff doubles to 200ms.
        FakeWebSocket.instances[1].close();
        vi.advanceTimersByTime(199);
        expect(FakeWebSocket.instances).toHaveLength(2);
        vi.advanceTimersByTime(1);
        expect(FakeWebSocket.instances).toHaveLength(3);

        // Server restarted (new server_id) triggers single resync catch-up and resets seq to new server's cursor.
        const ws3 = FakeWebSocket.instances[2];
        ws3.open();
        ws3.receive({ type: 'hello', seq: 1, server_id: 'srv-2', payload: { resync: true } });
        expect(resyncs).toEqual(['server_restarted']);

        // Subsequent reconnect must carry since=1&server=srv-2 (NOT stale since=7 from srv-1).
        ws3.close();
        vi.advanceTimersByTime(100);
        expect(FakeWebSocket.instances).toHaveLength(4);
        expect(FakeWebSocket.instances[3].url).toContain('since=1');
        expect(FakeWebSocket.instances[3].url).toContain('server=srv-2');

        client.stop();
    });

    test('forces reconnect when heartbeat pong times out', () => {
        const client = new RealtimeClient({
            path: '/ws',
            initialBackoffMs: 100,
            heartbeatMs: 500,
            pongTimeoutMs: 200,
            webSocketFactory: (url) => new FakeWebSocket(url) as unknown as WebSocket,
        });
        client.start();

        const ws1 = FakeWebSocket.instances[0];
        ws1.open();

        // Advance to heartbeat send.
        vi.advanceTimersByTime(500);
        expect(ws1.sent).toEqual([JSON.stringify({ type: 'ping' })]);

        // No pong arrives within 200ms -> socket closed and reconnect scheduled.
        vi.advanceTimersByTime(200);
        expect(ws1.closed).toBe(true);

        vi.advanceTimersByTime(100);
        expect(FakeWebSocket.instances).toHaveLength(2);

        client.stop();
    });

    test('stops reconnecting after account or share revocation', () => {
        const revoked: string[] = [];
        const client = new RealtimeClient({
            path: '/s/abc/ws',
            initialBackoffMs: 100,
            webSocketFactory: (url) => new FakeWebSocket(url) as unknown as WebSocket,
        });
        client.onRevoked((p) => revoked.push(p.reason));
        client.start();

        const ws1 = FakeWebSocket.instances[0];
        ws1.open();
        ws1.receive({ type: 'revoked', payload: { scope: 'share', reason: 'share_deleted' } });
        ws1.close();

        vi.advanceTimersByTime(5_000);
        expect(revoked).toEqual(['share_deleted']);
        expect(FakeWebSocket.instances).toHaveLength(1);

        client.stop();
    });

    test('recovers immediately when tab becomes visible after disconnect', () => {
        const client = new RealtimeClient({
            path: '/ws',
            initialBackoffMs: 5_000,
            webSocketFactory: (url) => new FakeWebSocket(url) as unknown as WebSocket,
        });
        client.start();

        const ws1 = FakeWebSocket.instances[0];
        ws1.open();
        ws1.close();
        expect(FakeWebSocket.instances).toHaveLength(1);

        Object.defineProperty(document, 'visibilityState', { value: 'visible', configurable: true });
        document.dispatchEvent(new Event('visibilitychange'));

        expect(FakeWebSocket.instances).toHaveLength(2);
        client.stop();
    });

    test('seeds initial server cursor before first WebSocket connect to replay missed events', () => {
        const client = new RealtimeClient({
            path: '/ws',
            webSocketFactory: (url) => new FakeWebSocket(url) as unknown as WebSocket,
        });
        client.seedCursor({ seq: 0, server_id: 'srv-init' });
        client.start();

        expect(FakeWebSocket.instances).toHaveLength(1);
        expect(FakeWebSocket.instances[0].url).toContain('server=srv-init');

        client.stop();
        client.resetCursor();
        client.seedCursor({ seq: 14, server_id: 'srv-init-2' });
        client.start();

        expect(FakeWebSocket.instances).toHaveLength(2);
        expect(FakeWebSocket.instances[1].url).toContain('since=14');
        expect(FakeWebSocket.instances[1].url).toContain('server=srv-init-2');
        client.stop();
    });

    test('identifies own tab origin for self-echo toast suppression', () => {
        setClientIdForTesting('tab-self-123');
        expect(getClientId()).toBe('tab-self-123');
        expect(isOwnOrigin('tab-self-123')).toBe(true);
        expect(isOwnOrigin('tab-other-456')).toBe(false);
        expect(isOwnOrigin('')).toBe(false);
        expect(isOwnOrigin(undefined)).toBe(false);
    });
});
