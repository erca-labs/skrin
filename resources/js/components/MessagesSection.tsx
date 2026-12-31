import { router } from '@inertiajs/react';
import { type FormEvent, useState } from 'react';

import { CheckboxField } from '@/components/CheckboxField';
import { SettingsSection } from '@/components/SettingsSection';
import { Alert } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Segmented, SegmentedItem } from '@/components/ui/segmented';
import { csrfToken } from '@/lib/csrf';
import { formatDateTime } from '@/lib/format';

export interface MessageSettings {
    enabled: boolean;
    format: 'ntfy' | 'json';
    /** Only the saved address's host: the rest can hold a token. */
    host: string;
    has_address: boolean;
}

interface Delivery {
    at: string;
    ok: boolean;
    reason?: string;
}

/** Where the owner's messages go when something needs attention. */
export function MessagesSection({
    settings,
    lastDelivery,
}: {
    settings: MessageSettings;
    lastDelivery?: Delivery | null;
}) {
    const [enabled, setEnabled] = useState(settings.enabled);
    const [format, setFormat] = useState(settings.format);
    const [address, setAddress] = useState('');
    const [clearAddress, setClearAddress] = useState(false);
    const [saving, setSaving] = useState(false);
    const [saved, setSaved] = useState(false);
    const [error, setError] = useState<string | undefined>();
    const [testing, setTesting] = useState(false);
    const [testResult, setTestResult] = useState<{ ok: boolean; message: string } | null>(null);

    const on = settings.enabled && settings.has_address;
    const failed = on && lastDelivery && !lastDelivery.ok ? lastDelivery : null;
    const keepsSaved = settings.has_address && !clearAddress;

    function save(event: FormEvent) {
        event.preventDefault();
        router.put(
            '/settings/messages',
            { enabled, format, webhook_url: address, clear_address: clearAddress },
            {
                preserveScroll: true,
                onStart: () => {
                    setSaving(true);
                    setSaved(false);
                    setError(undefined);
                },
                onError: (errors) => setError(errors.webhook_url ?? errors.format),
                onSuccess: () => {
                    setSaved(true);
                    setAddress('');
                    setClearAddress(false);
                },
                onFinish: () => setSaving(false),
            },
        );
    }

    async function sendTest() {
        setTesting(true);
        setTestResult(null);
        try {
            const response = await fetch('/settings/messages/test', {
                method: 'POST',
                headers: {
                    Accept: 'application/json',
                    'Content-Type': 'application/json',
                    'X-CSRF-TOKEN': csrfToken(),
                },
                body: JSON.stringify({ format, webhook_url: address }),
            });
            if (response.status === 429) {
                setTestResult({ ok: false, message: 'You sent several tests just now. Try again in a few minutes.' });
                return;
            }
            const payload = (await response.json().catch(() => null)) as {
                ok?: boolean;
                message?: string;
                error?: string;
            } | null;
            setTestResult(
                response.ok && payload?.ok
                    ? { ok: true, message: payload.message ?? 'Test message sent.' }
                    : { ok: false, message: payload?.error ?? "The test message wasn't delivered. Try again." },
            );
        } catch {
            setTestResult({ ok: false, message: 'Could not reach the server. Try again.' });
        } finally {
            setTesting(false);
        }
    }

    return (
        <SettingsSection title="Messages" state={failed ? "The last one wasn't delivered" : on ? settings.host : 'Off'}>
            <p className="text-sm text-muted-foreground">
                Get a message when something needs attention, such as sync stopping or the disk filling up, and another
                when it&apos;s solved. Messages never name files, folders, devices or people.
            </p>

            {failed && (
                <Alert variant="down">
                    <p className="text-sm">
                        The last message wasn&apos;t delivered {formatDateTime(failed.at)}. {failed.reason}
                    </p>
                </Alert>
            )}

            <form onSubmit={save} onChange={() => setSaved(false)} className="grid gap-4">
                <CheckboxField
                    label="Send messages"
                    description="Problems still show at the top of this page when this is off."
                    checked={enabled}
                    onChange={(event) => setEnabled(event.target.checked)}
                />

                <div className="grid gap-1.5">
                    <span id="message-format" className="text-sm font-semibold">
                        Send to
                    </span>
                    <Segmented
                        aria-labelledby="message-format"
                        value={format}
                        onValueChange={(value) => {
                            setSaved(false);
                            setFormat(value === 'json' ? 'json' : 'ntfy');
                        }}
                        className="justify-self-start"
                    >
                        <SegmentedItem value="ntfy">ntfy</SegmentedItem>
                        <SegmentedItem value="json">Other webhook</SegmentedItem>
                    </Segmented>
                    <p className="text-sm text-muted-foreground">
                        {format === 'ntfy'
                            ? 'The address of your ntfy topic, on ntfy.sh or your own server.'
                            : 'Skrin posts JSON with text and content fields, which Slack, Discord and many others show.'}
                    </p>
                </div>

                <Field
                    label="Address"
                    description={
                        keepsSaved
                            ? `Saved for ${settings.host}, encrypted. Leave blank to keep it.`
                            : 'It can hold a token. Skrin stores it encrypted and never shows it again.'
                    }
                    error={error}
                >
                    {(control) => (
                        <Input
                            type="url"
                            name="webhook_url"
                            value={address}
                            onChange={(event) => {
                                setAddress(event.target.value);
                                if (event.target.value) {
                                    setClearAddress(false);
                                }
                            }}
                            autoComplete="off"
                            spellCheck={false}
                            placeholder={
                                keepsSaved
                                    ? undefined
                                    : format === 'ntfy'
                                      ? 'https://ntfy.example.com/skrin'
                                      : 'https://hooks.example.com/…'
                            }
                            {...control}
                        />
                    )}
                </Field>

                {settings.has_address && (
                    <CheckboxField
                        label="Remove the saved address"
                        checked={clearAddress}
                        onChange={(event) => setClearAddress(event.target.checked)}
                    />
                )}

                {testResult && (
                    <Alert variant={testResult.ok ? 'default' : 'down'} role={testResult.ok ? 'status' : 'alert'}>
                        <p className="text-sm">{testResult.message}</p>
                    </Alert>
                )}

                <div className="flex flex-wrap items-center gap-2 pt-2">
                    <Button type="submit" disabled={saving}>
                        {saving ? 'Saving…' : 'Save settings'}
                    </Button>
                    <Button
                        type="button"
                        variant="outline"
                        disabled={testing || (!address.trim() && !keepsSaved)}
                        onClick={() => void sendTest()}
                    >
                        {testing ? 'Sending…' : 'Send a test message'}
                    </Button>
                    {saved && (
                        <span role="status" className="text-sm text-muted-foreground">
                            Saved
                        </span>
                    )}
                </div>
            </form>
        </SettingsSection>
    );
}
