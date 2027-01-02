import { useSyncExternalStore } from 'react';

import type { ChangeSummary, FolderEntriesPayload } from '@/lib/realtime';

export type ToastPauseReason = 'hover' | 'focus';

export interface ToastItem {
    id: string;
    message: string;
    scopeKey?: string;
    count: number;
    action?: string;
    folderName?: string;
    createdAt: number;
}

const DEFAULT_DURATION_MS = 5_000;
const COALESCE_WINDOW_MS = 1_500;
const MAX_TOASTS = 3;

let nextToastId = 1;
let toasts: ToastItem[] = [];
const timers = new Map<string, number>();
const pauseReasons = new Map<string, Set<ToastPauseReason>>();
const listeners = new Set<() => void>();

function notify(): void {
    for (const listener of listeners) {
        listener();
    }
}

function isPaused(id: string): boolean {
    const reasons = pauseReasons.get(id);
    return reasons !== undefined && reasons.size > 0;
}

function scheduleDismiss(id: string, durationMs = DEFAULT_DURATION_MS): void {
    if (isPaused(id)) {
        return;
    }
    const existing = timers.get(id);
    if (existing !== undefined) {
        window.clearTimeout(existing);
    }
    const timer = window.setTimeout(() => {
        dismissToast(id);
    }, durationMs);
    timers.set(id, timer);
}

export function pauseToastTimer(id: string, reason: ToastPauseReason = 'hover'): void {
    let reasons = pauseReasons.get(id);
    if (!reasons) {
        reasons = new Set();
        pauseReasons.set(id, reasons);
    }
    reasons.add(reason);

    const existing = timers.get(id);
    if (existing !== undefined) {
        window.clearTimeout(existing);
        timers.delete(id);
    }
}

export function resumeToastTimer(id: string, reason: ToastPauseReason = 'hover', durationMs = 2_500): void {
    const reasons = pauseReasons.get(id);
    if (reasons) {
        reasons.delete(reason);
        if (reasons.size === 0) {
            pauseReasons.delete(id);
        }
    }
    if (!isPaused(id) && toasts.some((t) => t.id === id)) {
        scheduleDismiss(id, durationMs);
    }
}

export function dismissToast(id: string): void {
    const existing = timers.get(id);
    if (existing !== undefined) {
        window.clearTimeout(existing);
        timers.delete(id);
    }
    pauseReasons.delete(id);
    const next = toasts.filter((t) => t.id !== id);
    if (next.length !== toasts.length) {
        toasts = next;
        notify();
    }
}

export function clearToasts(): void {
    for (const timer of timers.values()) {
        window.clearTimeout(timer);
    }
    timers.clear();
    pauseReasons.clear();
    if (toasts.length > 0) {
        toasts = [];
        notify();
    }
}

export interface PushToastOptions {
    message: string;
    scopeKey?: string;
    count?: number;
    action?: string;
    folderName?: string;
    coalesceMode?: 'count' | 'replace';
    durationMs?: number;
}

/**
 * Adds a calm notification toast, coalescing bursts sharing the same scopeKey
 * into a single summary message (e.g. "3 files changed in Photos").
 */
export function pushToast(options: PushToastOptions): string {
    const now = Date.now();
    const count = Math.max(1, options.count ?? 1);
    const mode = options.coalesceMode ?? (options.action ? 'count' : 'replace');

    if (options.scopeKey) {
        const existingIndex = toasts.findIndex(
            (item) => item.scopeKey === options.scopeKey && now - item.createdAt <= COALESCE_WINDOW_MS,
        );
        if (existingIndex !== -1) {
            const current = toasts[existingIndex];
            const combinedCount = mode === 'count' ? current.count + count : count;
            const combinedAction =
                mode === 'count' ? (current.action === options.action ? current.action : 'changed') : options.action;
            const folderName = options.folderName ?? current.folderName;
            const message =
                mode === 'count' ? formatCoalescedMessage(combinedCount, combinedAction, folderName) : options.message;

            const updated: ToastItem = {
                ...current,
                count: combinedCount,
                action: combinedAction,
                folderName,
                message,
                createdAt: now,
            };
            toasts = toasts.map((item, idx) => (idx === existingIndex ? updated : item));
            if (!isPaused(updated.id)) {
                scheduleDismiss(updated.id, options.durationMs);
            }
            notify();
            return updated.id;
        }
    }

    const id = `toast-${nextToastId++}`;
    const item: ToastItem = {
        id,
        message: options.message,
        scopeKey: options.scopeKey,
        count,
        action: options.action,
        folderName: options.folderName,
        createdAt: now,
    };

    const next = [...toasts, item];
    while (next.length > MAX_TOASTS) {
        const dropped = next.shift();
        if (dropped) {
            const t = timers.get(dropped.id);
            if (t !== undefined) {
                window.clearTimeout(t);
                timers.delete(dropped.id);
            }
            pauseReasons.delete(dropped.id);
        }
    }
    toasts = next;
    scheduleDismiss(id, options.durationMs);
    notify();
    return id;
}

export function formatCoalescedMessage(count: number, action?: string, folderName?: string): string {
    const verb =
        action === 'added' ? 'added' : action === 'removed' ? 'removed' : action === 'moved' ? 'moved' : 'changed';
    const noun = count === 1 ? '1 file' : `${count} files`;
    return folderName ? `${noun} ${verb} in ${folderName}` : `${noun} ${verb}`;
}

export function formatChangeSummaryToast(
    summary: ChangeSummary | undefined,
    folderName?: string,
    includeFolderName = false,
): string | null {
    if (!summary || summary.count <= 0) {
        return null;
    }
    const suffix = includeFolderName && folderName ? ` in ${folderName}` : '';
    if (summary.count === 1 && summary.name) {
        switch (summary.action) {
            case 'added':
                return `Added ${summary.name}${suffix}`;
            case 'removed':
                return `Removed ${summary.name}${suffix}`;
            case 'renamed':
                return summary.to_name
                    ? `Renamed ${summary.name} to ${summary.to_name}`
                    : `Renamed ${summary.name}${suffix}`;
            case 'moved':
                return `Moved ${summary.name}${suffix}`;
            default:
                return `Updated ${summary.name}${suffix}`;
        }
    }
    return formatCoalescedMessage(summary.count, summary.action, folderName);
}

/** Pushes a coalesced toast for a remote folder.entries delta. */
export function notifyRemoteFolderEntries(payload: FolderEntriesPayload, activeFolderId?: number): void {
    const includeFolder = activeFolderId !== undefined && activeFolderId !== payload.folder_id;
    const message = formatChangeSummaryToast(payload.summary, payload.folder_name, includeFolder);
    if (!message) {
        return;
    }
    pushToast({
        message,
        scopeKey: `folder:${payload.folder_id}`,
        count: payload.summary?.count ?? 1,
        action: payload.summary?.action ?? 'changed',
        folderName: payload.folder_name,
        coalesceMode: 'count',
    });
}

function subscribe(listener: () => void): () => void {
    listeners.add(listener);
    return () => listeners.delete(listener);
}

function getSnapshot(): ToastItem[] {
    return toasts;
}

export function useToasts(): ToastItem[] {
    return useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
}
