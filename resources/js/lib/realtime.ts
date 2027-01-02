import { router } from '@inertiajs/react';
import { useEffect, useRef } from 'react';

import type { Entry } from '@/pages/Folder';

export interface ChangeSummary {
    action: string;
    count: number;
    name?: string;
    to_name?: string;
}

export interface RenameDelta {
    from: string;
    to: string;
}

export interface FolderEntriesPayload {
    folder_id: number;
    folder_name: string;
    upserts?: Entry[];
    removed?: string[];
    renames?: RenameDelta[];
    folder_bytes?: number;
    dir_sizes?: Record<string, number>;
    conflicts_count?: number;
    summary?: ChangeSummary;
}

export interface FolderCardPayload {
    id: number;
    name: string;
    kind: 'personal' | 'shared';
    role: 'viewer' | 'editor';
    mine: boolean;
    can_trash: boolean;
}

export interface FoldersChangedPayload {
    action: 'upsert' | 'remove';
    folder?: FolderCardPayload;
    folder_id: number;
    folder_name?: string;
}

export interface EngineStatusPayload {
    engine_running?: boolean;
    conflicts_count?: number;
}

export interface TrashItemPayload {
    id: number;
    folder_id: number;
    folder_name: string;
    name: string;
    original_path: string;
    kind: 'file' | 'dir';
    size: number;
    deleted_at: string;
}

export interface SyncedTrashItemPayload {
    folder_id: number;
    folder_name: string;
    name: string;
    original_path: string;
    kind: 'file' | 'dir';
    size: number;
    deleted_at: string;
}

export interface TrashFolderPayload {
    id: number;
    name: string;
    kind: 'personal' | 'shared';
    deleted_at: string;
}

export interface TrashChangedPayload {
    upserts?: TrashItemPayload[];
    removed_ids?: number[];
    folder_upserts?: TrashFolderPayload[];
    removed_folder_ids?: number[];
    synced_folder_id?: number;
    synced_items?: SyncedTrashItemPayload[];
    removed_synced?: Array<{ folder_id: number; original_path: string }>;
    folder_sizes?: Record<string, number>;
}

export interface VersionPayload {
    folder_id: number;
    folder_name: string;
    version_path: string;
    original_path: string;
    name: string;
    size: number;
    saved_at: string;
}

export interface HistoryChangedPayload {
    folder_id: number;
    versions: VersionPayload[];
}

export interface ConflictPayload {
    folder_id: number;
    folder_name: string;
    conflict_path: string;
    original_path: string;
    name: string;
    conflict_size: number;
    original_size: number;
    original_exists: boolean;
    conflict_modified: string;
    original_modified: string;
    created_label: string;
}

export interface ConflictsChangedPayload {
    folder_id: number;
    conflicts: ConflictPayload[];
    total_conflicts?: number;
}

export interface DevicePayload {
    id: number;
    name: string;
    kind: string;
    connected: boolean;
    paused: boolean;
    last_seen_at: string;
}

export interface DevicesChangedPayload {
    upserts?: DevicePayload[];
    removed_ids?: number[];
}

export interface ShareItemPayload {
    id: number;
    folder_id: number;
    folder_name: string;
    path: string;
    name: string;
    kind: 'file' | 'dir';
    mode: 'view' | 'drop';
    url: string;
    has_password: boolean;
    expires_at: string;
    download_count: number;
    upload_count: number;
    max_bytes: number;
    uploaded_bytes: number;
}

export interface SharesChangedPayload {
    upserts?: ShareItemPayload[];
    removed_ids?: number[];
}

export interface ShareEntriesPayload {
    kind: 'file' | 'dir';
    size?: number;
    upserts?: Entry[];
    removed?: string[];
    renames?: RenameDelta[];
    summary?: ChangeSummary;
}

export interface ShareDropPayload {
    max_bytes: number;
    uploaded_bytes: number;
    remaining_bytes: number;
}

export interface RevokedPayload {
    scope: 'account' | 'session' | 'folder' | 'share';
    folder_id?: number;
    reason: string;
}

export interface HelloPayload {
    resync: boolean;
}

export interface ResyncPayload {
    reason: string;
}

export type RealtimeMessage =
    | { type: 'hello'; seq?: number; server_id?: string; origin?: string; payload?: HelloPayload }
    | { type: 'resync'; seq?: number; server_id?: string; origin?: string; payload?: ResyncPayload }
    | { type: 'revoked'; seq?: number; server_id?: string; origin?: string; payload: RevokedPayload }
    | { type: 'pong'; seq?: number; server_id?: string; origin?: string; payload?: undefined }
    | { type: 'folder.entries'; seq?: number; server_id?: string; origin?: string; payload: FolderEntriesPayload }
    | { type: 'folders.changed'; seq?: number; server_id?: string; origin?: string; payload: FoldersChangedPayload }
    | { type: 'engine.status'; seq?: number; server_id?: string; origin?: string; payload: EngineStatusPayload }
    | { type: 'trash.changed'; seq?: number; server_id?: string; origin?: string; payload: TrashChangedPayload }
    | { type: 'history.changed'; seq?: number; server_id?: string; origin?: string; payload: HistoryChangedPayload }
    | { type: 'conflicts.changed'; seq?: number; server_id?: string; origin?: string; payload: ConflictsChangedPayload }
    | { type: 'devices.changed'; seq?: number; server_id?: string; origin?: string; payload: DevicesChangedPayload }
    | { type: 'shares.changed'; seq?: number; server_id?: string; origin?: string; payload: SharesChangedPayload }
    | { type: 'share.entries'; seq?: number; server_id?: string; origin?: string; payload: ShareEntriesPayload }
    | { type: 'share.drop'; seq?: number; server_id?: string; origin?: string; payload: ShareDropPayload };

export const CLIENT_ID_HEADER = 'X-Skrin-Client-ID';

function createTabClientId(): string {
    if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
        return crypto.randomUUID();
    }
    return `tab-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
}

let tabClientId = createTabClientId();

/** Stable per-tab identifier sent on mutations so this tab skips redundant remote-change toasts. */
export function getClientId(): string {
    return tabClientId;
}

/** Replaces the per-tab identifier (used in unit tests). */
export function setClientIdForTesting(id: string): void {
    tabClientId = id;
}

/** Reports whether a realtime event originated from this browser tab. */
export function isOwnOrigin(origin?: string): boolean {
    return Boolean(origin && origin === tabClientId);
}

/** Attaches X-Skrin-Client-ID to every non-GET Inertia visit. */
export function attachClientIdToInertia(): () => void {
    return router.on('before', ({ detail: { visit } }) => {
        if (visit.method !== 'get') {
            visit.headers = {
                ...visit.headers,
                [CLIENT_ID_HEADER]: getClientId(),
            };
        }
    });
}

export interface RealtimeCursor {
    seq: number;
    server_id: string;
}

export interface RealtimeClientOptions {
    path: string;
    initialBackoffMs?: number;
    maxBackoffMs?: number;
    heartbeatMs?: number;
    pongTimeoutMs?: number;
    webSocketFactory?: (url: string) => WebSocket;
}

type MessageListener = (msg: RealtimeMessage) => void;
type ResyncListener = (reason: string) => void;
type RevokedListener = (payload: RevokedPayload) => void;

const DEFAULT_INITIAL_BACKOFF_MS = 1_000;
const DEFAULT_MAX_BACKOFF_MS = 30_000;
const DEFAULT_HEARTBEAT_MS = 25_000;
const DEFAULT_PONG_TIMEOUT_MS = 10_000;
const MAX_RECENT_MESSAGES = 64;

function buildWebSocketUrl(path: string, lastSeq: number, lastServerId: string | null): string {
    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const url = new URL(path, `${protocol}//${window.location.host}`);
    if (lastSeq > 0) {
        url.searchParams.set('since', String(lastSeq));
    }
    if (lastServerId) {
        url.searchParams.set('server', lastServerId);
    }
    return url.toString();
}

export class RealtimeClient {
    private readonly path: string;
    private readonly initialBackoffMs: number;
    private readonly maxBackoffMs: number;
    private readonly heartbeatMs: number;
    private readonly pongTimeoutMs: number;
    private readonly wsFactory: (url: string) => WebSocket;

    private ws: WebSocket | null = null;
    private running = false;
    private permanentlyRevoked = false;
    private attempt = 0;
    private lastSeq = 0;
    private lastServerId: string | null = null;
    private lastActivityAt = 0;
    private recentMessages: RealtimeMessage[] = [];
    private droppedUpToSeq = 0;

    private reconnectTimer: number | undefined;
    private heartbeatTimer: number | undefined;
    private pongTimer: number | undefined;

    private readonly messageListeners = new Set<MessageListener>();
    private readonly resyncListeners = new Set<ResyncListener>();
    private readonly revokedListeners = new Set<RevokedListener>();

    constructor(options: RealtimeClientOptions) {
        this.path = options.path;
        this.initialBackoffMs = options.initialBackoffMs ?? DEFAULT_INITIAL_BACKOFF_MS;
        this.maxBackoffMs = options.maxBackoffMs ?? DEFAULT_MAX_BACKOFF_MS;
        this.heartbeatMs = options.heartbeatMs ?? DEFAULT_HEARTBEAT_MS;
        this.pongTimeoutMs = options.pongTimeoutMs ?? DEFAULT_PONG_TIMEOUT_MS;
        this.wsFactory = options.webSocketFactory ?? ((url) => new WebSocket(url));
    }

    /** Seeds the initial server cursor captured before page-data queries so the first
     * WebSocket connection replays any changes that occurred before subscribing. */
    seedCursor(cursor?: RealtimeCursor): void {
        if (!cursor || !cursor.server_id || this.lastServerId !== null) {
            return;
        }
        this.lastSeq = typeof cursor.seq === 'number' && cursor.seq >= 0 ? cursor.seq : 0;
        this.lastServerId = cursor.server_id;
    }

    /** Clears the remembered server cursor and buffered messages (e.g. on sign-out). */
    resetCursor(): void {
        this.lastSeq = 0;
        this.lastServerId = null;
        this.recentMessages = [];
        this.droppedUpToSeq = 0;
    }

    /** Returns domain messages already consumed on this open socket after a page's snapshot cursor,
     * or needsResync=true if the server restarted or the client buffer has already rolled past cursor.seq. */
    getMissedMessages(cursor?: RealtimeCursor): { messages: RealtimeMessage[]; needsResync: boolean } {
        if (!cursor || !cursor.server_id || this.lastServerId === null) {
            return { messages: [], needsResync: false };
        }
        if (cursor.server_id !== this.lastServerId) {
            return { messages: [], needsResync: true };
        }
        if (cursor.seq >= this.lastSeq) {
            return { messages: [], needsResync: false };
        }
        if (cursor.seq < this.droppedUpToSeq) {
            return { messages: [], needsResync: true };
        }
        return {
            messages: this.recentMessages.filter((m) => typeof m.seq === 'number' && m.seq > cursor.seq),
            needsResync: false,
        };
    }

    start(): void {
        if (this.running) {
            return;
        }
        if (typeof WebSocket === 'undefined' && this.wsFactory.length === 0) {
            return;
        }
        this.running = true;
        this.permanentlyRevoked = false;
        this.attempt = 0;

        document.addEventListener('visibilitychange', this.handleVisibilityChange);
        window.addEventListener('online', this.handleOnline);

        this.connect();
    }

    stop(): void {
        if (!this.running) {
            return;
        }
        this.running = false;
        this.clearTimers();
        document.removeEventListener('visibilitychange', this.handleVisibilityChange);
        window.removeEventListener('online', this.handleOnline);

        if (this.ws) {
            const socket = this.ws;
            this.ws = null;
            socket.onopen = null;
            socket.onmessage = null;
            socket.onerror = null;
            socket.onclose = null;
            try {
                socket.close(1000, 'client closing');
            } catch {
                // Ignore close errors on already-closed sockets.
            }
        }
    }

    onMessage(listener: MessageListener): () => void {
        this.messageListeners.add(listener);
        return () => this.messageListeners.delete(listener);
    }

    onResync(listener: ResyncListener): () => void {
        this.resyncListeners.add(listener);
        return () => this.resyncListeners.delete(listener);
    }

    onRevoked(listener: RevokedListener): () => void {
        this.revokedListeners.add(listener);
        return () => this.revokedListeners.delete(listener);
    }

    /** Injects a parsed message directly (used by page-level unit tests). */
    dispatchForTesting(msg: RealtimeMessage): void {
        this.handleParsedMessage(msg);
    }

    private connect(): void {
        if (!this.running || this.permanentlyRevoked) {
            return;
        }
        this.clearTimers();
        if (this.ws) {
            const previous = this.ws;
            this.ws = null;
            previous.onopen = null;
            previous.onmessage = null;
            previous.onerror = null;
            previous.onclose = null;
            try {
                previous.close(1000, 'replacing socket');
            } catch {
                // Ignore close errors on stale sockets.
            }
        }

        let socket: WebSocket;
        try {
            socket = this.wsFactory(buildWebSocketUrl(this.path, this.lastSeq, this.lastServerId));
        } catch {
            this.scheduleReconnect();
            return;
        }
        this.ws = socket;

        socket.onopen = () => {
            if (this.ws !== socket) {
                return;
            }
            this.attempt = 0;
            this.lastActivityAt = Date.now();
            this.startHeartbeat();
        };

        socket.onmessage = (event) => {
            if (this.ws !== socket) {
                return;
            }
            this.lastActivityAt = Date.now();
            this.clearPongTimer();
            if (typeof event.data !== 'string') {
                return;
            }
            try {
                const parsed = JSON.parse(event.data) as RealtimeMessage;
                if (parsed && typeof parsed.type === 'string') {
                    this.handleParsedMessage(parsed);
                }
            } catch {
                // Ignore malformed JSON frames.
            }
        };

        socket.onerror = () => {
            // Browser fires onclose immediately after onerror.
        };

        socket.onclose = () => {
            if (this.ws !== socket) {
                return;
            }
            this.ws = null;
            this.clearHeartbeat();
            if (this.running && !this.permanentlyRevoked) {
                this.scheduleReconnect();
            }
        };
    }

    private handleParsedMessage(msg: RealtimeMessage): void {
        if (msg.type === 'pong') {
            return;
        }

        if (msg.type === 'hello') {
            const prevServer = this.lastServerId;
            if (msg.server_id) {
                this.lastServerId = msg.server_id;
            }
            const restarted = prevServer !== null && msg.server_id !== undefined && prevServer !== msg.server_id;
            if (restarted) {
                this.lastSeq = typeof msg.seq === 'number' ? msg.seq : 0;
                this.recentMessages = [];
                this.droppedUpToSeq = this.lastSeq;
            } else if (typeof msg.seq === 'number' && msg.seq > this.lastSeq) {
                this.lastSeq = msg.seq;
            }
            if (msg.payload?.resync || restarted) {
                this.recentMessages = [];
                this.droppedUpToSeq = this.lastSeq;
                this.emitResync(restarted ? 'server_restarted' : 'gap');
            }
            return;
        }

        if (typeof msg.seq === 'number' && msg.seq > this.lastSeq) {
            this.lastSeq = msg.seq;
        }

        if (msg.type === 'resync') {
            if (msg.server_id) {
                this.lastServerId = msg.server_id;
            }
            this.recentMessages = [];
            this.droppedUpToSeq = this.lastSeq;
            this.emitResync(msg.payload?.reason ?? 'gap');
            return;
        }

        if (msg.type === 'revoked') {
            if (msg.payload.scope !== 'folder') {
                this.permanentlyRevoked = true;
            }
            for (const listener of this.revokedListeners) {
                listener(msg.payload);
            }
            return;
        }

        if (typeof msg.seq === 'number' && msg.seq > 0) {
            this.recentMessages.push(msg);
            if (this.recentMessages.length > MAX_RECENT_MESSAGES) {
                const dropped = this.recentMessages.shift();
                if (dropped && typeof dropped.seq === 'number' && dropped.seq > this.droppedUpToSeq) {
                    this.droppedUpToSeq = dropped.seq;
                }
            }
        }

        for (const listener of this.messageListeners) {
            listener(msg);
        }
    }

    private emitResync(reason: string): void {
        for (const listener of this.resyncListeners) {
            listener(reason);
        }
    }

    private startHeartbeat(): void {
        this.clearHeartbeat();
        this.heartbeatTimer = window.setInterval(() => {
            if (!this.ws || this.ws.readyState !== 1) {
                return;
            }
            try {
                this.ws.send(JSON.stringify({ type: 'ping' }));
            } catch {
                this.forceReconnect();
                return;
            }
            this.clearPongTimer();
            this.pongTimer = window.setTimeout(() => {
                this.forceReconnect();
            }, this.pongTimeoutMs);
        }, this.heartbeatMs);
    }

    private forceReconnect(): void {
        this.clearHeartbeat();
        if (this.ws) {
            const socket = this.ws;
            this.ws = null;
            socket.onopen = null;
            socket.onmessage = null;
            socket.onerror = null;
            socket.onclose = null;
            try {
                socket.close(4000, 'heartbeat timeout');
            } catch {
                // Ignore close failures.
            }
        }
        if (this.running && !this.permanentlyRevoked) {
            this.scheduleReconnect();
        }
    }

    private scheduleReconnect(): void {
        if (this.reconnectTimer !== undefined || !this.running || this.permanentlyRevoked) {
            return;
        }
        const delay = Math.min(this.maxBackoffMs, this.initialBackoffMs * 2 ** this.attempt);
        this.attempt += 1;
        this.reconnectTimer = window.setTimeout(() => {
            this.reconnectTimer = undefined;
            this.connect();
        }, delay);
    }

    private clearPongTimer(): void {
        if (this.pongTimer !== undefined) {
            window.clearTimeout(this.pongTimer);
            this.pongTimer = undefined;
        }
    }

    private clearHeartbeat(): void {
        if (this.heartbeatTimer !== undefined) {
            window.clearInterval(this.heartbeatTimer);
            this.heartbeatTimer = undefined;
        }
        this.clearPongTimer();
    }

    private clearTimers(): void {
        this.clearHeartbeat();
        if (this.reconnectTimer !== undefined) {
            window.clearTimeout(this.reconnectTimer);
            this.reconnectTimer = undefined;
        }
    }

    private readonly handleVisibilityChange = () => {
        if (document.visibilityState !== 'visible' || !this.running || this.permanentlyRevoked) {
            return;
        }
        if (this.ws && this.ws.readyState === 0) {
            return;
        }
        if (!this.ws || this.ws.readyState !== 1) {
            this.attempt = 0;
            this.clearTimers();
            this.connect();
            return;
        }
        // After tab sleep, probe the socket immediately to detect dead TCP connections.
        const silentFor = Date.now() - this.lastActivityAt;
        if (silentFor >= this.heartbeatMs) {
            try {
                this.ws.send(JSON.stringify({ type: 'ping' }));
                this.clearPongTimer();
                this.pongTimer = window.setTimeout(() => {
                    this.forceReconnect();
                }, this.pongTimeoutMs);
            } catch {
                this.forceReconnect();
            }
        }
    };

    private readonly handleOnline = () => {
        if (!this.running || this.permanentlyRevoked) {
            return;
        }
        if (!this.ws || (this.ws.readyState !== 0 && this.ws.readyState !== 1)) {
            this.attempt = 0;
            this.clearTimers();
            this.connect();
        }
    };
}

/** Shared WebSocket client for authenticated browser sessions (/ws). */
export const appRealtime = new RealtimeClient({ path: '/ws' });

export interface ReconcileMissedOptions {
    cursor?: RealtimeCursor;
    types: readonly RealtimeMessage['type'][];
    reloadOnly: string[];
}

/** Subscribes to live messages on the authenticated /ws stream, optionally replaying
 * any messages already consumed on the open socket after the page's snapshot cursor. */
export function useRealtimeMessage(handler: MessageListener, reconcile?: ReconcileMissedOptions): void {
    const ref = useRef(handler);
    ref.current = handler;
    const reconcileRef = useRef(reconcile);
    reconcileRef.current = reconcile;

    useEffect(() => appRealtime.onMessage((msg) => ref.current(msg)), []);

    const cursorSeq = reconcile?.cursor?.seq;
    const cursorServer = reconcile?.cursor?.server_id;
    useEffect(() => {
        const cfg = reconcileRef.current;
        if (!cfg?.cursor || cursorSeq === undefined || !cursorServer) {
            return;
        }
        const missed = appRealtime.getMissedMessages(cfg.cursor);
        if (missed.needsResync) {
            router.reload({ only: [...cfg.reloadOnly, 'realtime'] });
            return;
        }
        for (const msg of missed.messages) {
            if (cfg.types.includes(msg.type)) {
                ref.current(msg);
            }
        }
    }, [cursorSeq, cursorServer]);
}

/** Subscribes to gap/restart catch-up signals on the authenticated /ws stream. */
export function useRealtimeResync(handler: ResyncListener): void {
    const ref = useRef(handler);
    ref.current = handler;

    useEffect(() => appRealtime.onResync((reason) => ref.current(reason)), []);
}

/** Subscribes to immediate revocation signals on the authenticated /ws stream. */
export function useRealtimeRevoked(handler: RevokedListener): void {
    const ref = useRef(handler);
    ref.current = handler;

    useEffect(() => appRealtime.onRevoked((payload) => ref.current(payload)), []);
}

const activeShareClients = new Map<string, RealtimeClient>();

/** Returns the active public share RealtimeClient for slug (used by tests). */
export function getShareRealtimeClientForTesting(slug: string): RealtimeClient | undefined {
    return activeShareClients.get(slug);
}

/** Connects a public share page (/s/{slug}) to its share-scoped WebSocket (/s/{slug}/ws). */
export function useShareRealtime(
    slug: string,
    handlers: {
        cursor?: RealtimeCursor;
        onMessage?: MessageListener;
        onResync?: ResyncListener;
        onRevoked?: RevokedListener;
    },
): void {
    const ref = useRef(handlers);
    ref.current = handlers;

    useEffect(() => {
        if (!slug || typeof WebSocket === 'undefined') {
            return;
        }
        const client = new RealtimeClient({ path: `/s/${encodeURIComponent(slug)}/ws` });
        client.seedCursor(ref.current.cursor);
        activeShareClients.set(slug, client);
        const offMessage = client.onMessage((msg) => ref.current.onMessage?.(msg));
        const offResync = client.onResync((reason) => ref.current.onResync?.(reason));
        const offRevoked = client.onRevoked((payload) => ref.current.onRevoked?.(payload));
        client.start();

        return () => {
            offMessage();
            offResync();
            offRevoked();
            client.stop();
            if (activeShareClients.get(slug) === client) {
                activeShareClients.delete(slug);
            }
        };
    }, [slug]);
}
