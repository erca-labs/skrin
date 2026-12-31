import { router } from '@inertiajs/react';
import { ChevronRightIcon } from 'lucide-react';
import { type FormEvent, useState } from 'react';

import { CheckboxField } from '@/components/CheckboxField';
import { CopyableCode } from '@/components/CopyableCode';
import { PasswordInput } from '@/components/PasswordInput';
import { SettingsSection } from '@/components/SettingsSection';
import { Alert } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { csrfToken } from '@/lib/csrf';

export interface OIDCSettings {
    source: 'none' | 'environment' | 'database';
    enabled: boolean;
    provider_name: string;
    issuer_url: string;
    client_id: string;
    has_secret: boolean;
    redirect_uri: string;
    authorize_url: string;
    token_url: string;
    userinfo_url: string;
    scopes: string;
    allow_signup: boolean;
}

/** Fields under "More options", which opens when one of them has an error. */
const moreOptions = ['provider_name', 'redirect_uri', 'authorize_url', 'token_url', 'userinfo_url', 'scopes'];

/** Lets people sign in with Pocket ID or another OpenID Connect provider. */
export function SingleSignOnSection({ oidc }: { oidc: OIDCSettings }) {
    const [enabled, setEnabled] = useState(oidc.enabled);
    const [providerName, setProviderName] = useState(oidc.provider_name || 'Pocket ID');
    const [issuerUrl, setIssuerUrl] = useState(oidc.issuer_url);
    const [clientId, setClientId] = useState(oidc.client_id);
    const [clientSecret, setClientSecret] = useState('');
    const [clearSecret, setClearSecret] = useState(false);
    const [allowSignup, setAllowSignup] = useState(oidc.allow_signup);
    const [redirectUri, setRedirectUri] = useState(oidc.redirect_uri);
    const [authorizeUrl, setAuthorizeUrl] = useState(oidc.authorize_url);
    const [tokenUrl, setTokenUrl] = useState(oidc.token_url);
    const [userinfoUrl, setUserinfoUrl] = useState(oidc.userinfo_url);
    const [scopes, setScopes] = useState(oidc.scopes || 'openid profile email');

    const [saving, setSaving] = useState(false);
    const [saved, setSaved] = useState(false);
    const [errors, setErrors] = useState<Record<string, string>>({});
    const [moreOpen, setMoreOpen] = useState(false);

    const [testing, setTesting] = useState(false);
    const [testResult, setTestResult] = useState<{ ok: boolean; message: string } | null>(null);

    const origin = typeof window !== 'undefined' ? window.location.origin : '';
    const callbackUrl = redirectUri.trim()
        ? redirectUri.trim().startsWith('/')
            ? `${origin}${redirectUri.trim()}`
            : redirectUri.trim()
        : `${origin}/auth/oidc/callback`;

    // The fields matter only when single sign-on is on. A rejected one always
    // shows, so saving never fails without saying why.
    const showFields = enabled || Object.keys(errors).length > 0;

    function submit(event: FormEvent) {
        event.preventDefault();
        setSaving(true);
        setSaved(false);
        setErrors({});
        router.put(
            '/settings/oidc',
            {
                enabled,
                provider_name: providerName,
                issuer_url: issuerUrl,
                client_id: clientId,
                client_secret: clientSecret,
                clear_secret: clearSecret,
                redirect_uri: redirectUri,
                authorize_url: authorizeUrl,
                token_url: tokenUrl,
                userinfo_url: userinfoUrl,
                scopes,
                allow_signup: allowSignup,
            },
            {
                preserveScroll: true,
                onError: (nextErrors) => {
                    setErrors(nextErrors);
                    if (moreOptions.some((field) => nextErrors[field])) {
                        setMoreOpen(true);
                    }
                },
                onSuccess: () => {
                    setSaved(true);
                    setClientSecret('');
                    setClearSecret(false);
                },
                onFinish: () => setSaving(false),
            },
        );
    }

    async function testConnection() {
        setTesting(true);
        setTestResult(null);
        try {
            const response = await fetch('/settings/oidc/test', {
                method: 'POST',
                headers: {
                    Accept: 'application/json',
                    'Content-Type': 'application/json',
                    'X-CSRF-TOKEN': csrfToken(),
                },
                body: JSON.stringify({
                    issuer_url: issuerUrl,
                    authorize_url: authorizeUrl,
                    token_url: tokenUrl,
                    userinfo_url: userinfoUrl,
                }),
            });
            const payload = (await response.json().catch(() => null)) as {
                ok?: boolean;
                message?: string;
                error?: string;
            } | null;
            if (response.ok && payload?.ok) {
                setTestResult({ ok: true, message: payload.message ?? 'Connected to provider discovery endpoint.' });
            } else {
                setTestResult({
                    ok: false,
                    message: payload?.error ?? 'Could not reach the provider discovery endpoint.',
                });
            }
        } catch {
            setTestResult({ ok: false, message: 'Could not reach the server. Try again.' });
        } finally {
            setTesting(false);
        }
    }

    return (
        <SettingsSection title="Single sign-on" state={oidc.enabled ? oidc.provider_name || 'On' : 'Off'}>
            <p className="text-sm text-muted-foreground">
                Let people sign in with Pocket ID or another OpenID Connect provider.
                {oidc.source === 'environment' &&
                    ' Currently loaded from environment variables. Saving here overrides them.'}
            </p>

            <form onSubmit={submit} onChange={() => setSaved(false)} className="grid gap-4">
                <CheckboxField
                    label="Enable single sign-on"
                    description="Shows a sign-in button on the login, setup, and invite pages."
                    checked={enabled}
                    onChange={(event) => setEnabled(event.target.checked)}
                />

                {showFields && (
                    <>
                        <div className="grid gap-1.5">
                            <span className="text-sm font-semibold">Callback URL</span>
                            <CopyableCode code={callbackUrl} name="the callback URL" />
                            <p className="text-sm text-muted-foreground">
                                Paste this into your provider when you add Skrin there.
                            </p>
                        </div>

                        <Field label="Issuer URL" description="Your provider's address." error={errors.issuer_url}>
                            {(control) => (
                                <Input
                                    type="url"
                                    value={issuerUrl}
                                    onChange={(event) => setIssuerUrl(event.target.value)}
                                    placeholder="https://id.example.com"
                                    {...control}
                                />
                            )}
                        </Field>

                        <Field label="Client ID" error={errors.client_id}>
                            {(control) => (
                                <Input
                                    value={clientId}
                                    onChange={(event) => setClientId(event.target.value)}
                                    autoComplete="off"
                                    {...control}
                                />
                            )}
                        </Field>

                        <Field
                            label="Client secret"
                            description={
                                oidc.has_secret && !clearSecret
                                    ? 'Saved, encrypted. Leave blank to keep it.'
                                    : 'Skrin stores it encrypted and never shows it again.'
                            }
                            error={errors.client_secret}
                        >
                            {(control) => (
                                <PasswordInput
                                    value={clientSecret}
                                    onChange={(event) => {
                                        setClientSecret(event.target.value);
                                        if (event.target.value) {
                                            setClearSecret(false);
                                        }
                                    }}
                                    autoComplete="new-password"
                                    {...control}
                                />
                            )}
                        </Field>

                        <CheckboxField
                            label="Allow new users to sign up"
                            description="When off, only existing accounts and people with an invite link can sign in."
                            checked={allowSignup}
                            onChange={(event) => setAllowSignup(event.target.checked)}
                        />

                        <details
                            className="group"
                            open={moreOpen}
                            onToggle={(event) => setMoreOpen(event.currentTarget.open)}
                        >
                            <summary className="inline-flex cursor-pointer list-none items-center gap-1.5 text-sm font-medium text-muted-foreground hover:text-foreground [&::-webkit-details-marker]:hidden">
                                <ChevronRightIcon
                                    aria-hidden="true"
                                    className="size-4 transition-transform group-open:rotate-90"
                                />
                                More options
                            </summary>
                            <div className="mt-4 grid gap-4">
                                <Field label="Provider name" error={errors.provider_name}>
                                    {(control) => (
                                        <Input
                                            value={providerName}
                                            onChange={(event) => setProviderName(event.target.value)}
                                            placeholder="Pocket ID"
                                            maxLength={80}
                                            {...control}
                                        />
                                    )}
                                </Field>

                                {oidc.has_secret && (
                                    <CheckboxField
                                        label="Remove saved client secret"
                                        checked={clearSecret}
                                        onChange={(event) => setClearSecret(event.target.checked)}
                                    />
                                )}

                                <p className="text-sm text-muted-foreground">
                                    Skrin finds the addresses below by itself. Fill them in only if your provider needs
                                    it.
                                </p>
                                <Field
                                    label="Redirect URI override"
                                    description="Optional. Leave blank to use /auth/oidc/callback on the current address."
                                    error={errors.redirect_uri}
                                >
                                    {(control) => (
                                        <Input
                                            value={redirectUri}
                                            onChange={(event) => setRedirectUri(event.target.value)}
                                            placeholder="https://skrin.example.com/auth/oidc/callback"
                                            {...control}
                                        />
                                    )}
                                </Field>
                                <Field label="Authorization URL" error={errors.authorize_url}>
                                    {(control) => (
                                        <Input
                                            value={authorizeUrl}
                                            onChange={(event) => setAuthorizeUrl(event.target.value)}
                                            placeholder="https://id.example.com/authorize"
                                            {...control}
                                        />
                                    )}
                                </Field>
                                <Field label="Token URL" error={errors.token_url}>
                                    {(control) => (
                                        <Input
                                            value={tokenUrl}
                                            onChange={(event) => setTokenUrl(event.target.value)}
                                            placeholder="https://id.example.com/api/oidc/token"
                                            {...control}
                                        />
                                    )}
                                </Field>
                                <Field label="Userinfo URL" error={errors.userinfo_url}>
                                    {(control) => (
                                        <Input
                                            value={userinfoUrl}
                                            onChange={(event) => setUserinfoUrl(event.target.value)}
                                            placeholder="https://id.example.com/api/oidc/userinfo"
                                            {...control}
                                        />
                                    )}
                                </Field>
                                <Field label="Scopes" error={errors.scopes}>
                                    {(control) => (
                                        <Input
                                            value={scopes}
                                            onChange={(event) => setScopes(event.target.value)}
                                            placeholder="openid profile email"
                                            {...control}
                                        />
                                    )}
                                </Field>
                            </div>
                        </details>
                    </>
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
                    {showFields && (
                        <Button
                            type="button"
                            variant="outline"
                            disabled={testing || (!issuerUrl.trim() && !(authorizeUrl && tokenUrl && userinfoUrl))}
                            onClick={() => void testConnection()}
                        >
                            {testing ? 'Testing…' : 'Test connection'}
                        </Button>
                    )}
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
