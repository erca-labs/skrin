import { fireEvent, render, screen, within } from '@testing-library/react';
import { expect, test, vi } from 'vitest';

const { router } = vi.hoisted(() => ({ router: { put: vi.fn(), delete: vi.fn(), post: vi.fn() } }));

vi.mock('@inertiajs/react', () => ({
    Link: ({ children, href, ...props }: React.AnchorHTMLAttributes<HTMLAnchorElement> & { href: string }) => (
        <a href={href} {...props}>
            {children}
        </a>
    ),
    Form: ({ children, ...props }: React.FormHTMLAttributes<HTMLFormElement>) => <form {...props}>{children}</form>,
    router,
    usePage: () => ({ props: { user: { name: 'Pat', role: 'owner' } } }),
}));

import type { ServerStatus } from '@/components/ServerHealth';

import Server from './Server';

const status: ServerStatus = {
    checked_at: null,
    problems: [],
    sync: { configured: false, running: false, since: null, folders_failing: null, last_problem: null },
    disks: [],
    uploads: { count: 0, bytes: 0 },
    backup: { state: 'ok', made_at: '2026-12-27T03:00:00Z' },
    devices: [],
    messages: { on: false, last_delivery: null },
};
const update = { state: 'unreleased' as const, latest: '', url: '', checked_at: null };
const noMessages = { enabled: false, format: 'ntfy' as const, host: '', has_address: false };

const oidc = {
    source: 'none' as const,
    enabled: false,
    provider_name: '',
    issuer_url: '',
    client_id: '',
    has_secret: false,
    redirect_uri: '',
    authorize_url: '',
    token_url: '',
    userinfo_url: '',
    scopes: '',
    allow_signup: true,
};

/** The collapsible section with this title. */
function section(title: string): HTMLElement {
    const details = screen.getByText(title).closest('details');
    if (!details) {
        throw new Error(`"${title}" is not a section title`);
    }

    return details;
}

test('renders callback URL and saved secret notice', () => {
    render(
        <Server
            status={status}
            messages={noMessages}
            oidc={{
                source: 'environment',
                enabled: true,
                provider_name: 'Pocket ID',
                issuer_url: 'https://id.example.com',
                client_id: 'skrin-client',
                has_secret: true,
                redirect_uri: '',
                authorize_url: '',
                token_url: '',
                userinfo_url: '',
                scopes: 'openid profile email',
                allow_signup: true,
            }}
            version="0.3.8"
            update={update}
        />,
    );

    expect(screen.getByRole('heading', { name: 'Admin' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Server' })).toHaveAttribute('aria-current', 'page');
    expect(screen.getByRole('link', { name: 'People' })).toHaveAttribute('href', '/admin/people');
    expect(screen.getByText('Everything is working.')).toBeInTheDocument();
    expect(section('Single sign-on')).not.toHaveAttribute('open');
    expect(section('Single sign-on')).toHaveTextContent('Pocket ID');
    fireEvent.click(screen.getByText('Single sign-on'));
    expect(section('Single sign-on')).toHaveAttribute('open');
    expect(screen.getByText(/\/auth\/oidc\/callback$/)).toBeInTheDocument();
    expect(screen.getByText(/Currently loaded from environment variables/)).toBeInTheDocument();
    expect(screen.getByText('Saved, encrypted. Leave blank to keep it.')).toBeInTheDocument();
    expect(within(section('Single sign-on')).getByRole('button', { name: 'Save settings' })).toBeInTheDocument();
    expect(screen.getByText('Version 0.3.8')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Test connection' })).toBeEnabled();
});

test('asks for provider details only when single sign-on is on', () => {
    render(<Server status={status} messages={noMessages} oidc={oidc} version="dev" update={update} />);
    expect(section('Single sign-on')).toHaveTextContent('Off');
    fireEvent.click(screen.getByText('Single sign-on'));

    expect(screen.queryByLabelText('Issuer URL')).not.toBeInTheDocument();
    expect(screen.queryByText('Test connection')).not.toBeInTheDocument();

    fireEvent.click(screen.getByLabelText(/Enable single sign-on/));
    expect(screen.getByLabelText('Issuer URL')).toBeInTheDocument();
    expect(section('More options')).not.toHaveAttribute('open');
});

test('shows a rejected field even when it would be hidden', () => {
    router.put.mockImplementationOnce((_url, _data, options) =>
        options.onError({ token_url: 'Enter a valid http:// or https:// URL.' }),
    );
    render(
        <Server
            status={status}
            messages={noMessages}
            oidc={{ ...oidc, token_url: 'nope' }}
            version="dev"
            update={update}
        />,
    );
    fireEvent.click(screen.getByText('Single sign-on'));
    fireEvent.click(within(section('Single sign-on')).getByRole('button', { name: 'Save settings' }));

    expect(section('More options')).toHaveAttribute('open');
    expect(screen.getByText('Enter a valid http:// or https:// URL.')).toBeInTheDocument();
});

test('messages stay closed, show only the saved host, and send a test to the typed address', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ ok: true, message: 'Test message sent. Check that it arrived.' }), {
            status: 200,
        }),
    );
    vi.stubGlobal('fetch', fetchMock);
    render(
        <Server
            status={status}
            oidc={oidc}
            version="development"
            update={update}
            messages={{ enabled: true, format: 'ntfy', host: 'ntfy.home.lan', has_address: true }}
        />,
    );

    const messages = section('Messages');
    expect(messages).not.toHaveAttribute('open');
    expect(messages).toHaveTextContent('Messagesntfy.home.lan');
    expect(messages).toHaveTextContent('Saved for ntfy.home.lan, encrypted. Leave blank to keep it.');

    fireEvent.change(screen.getByLabelText('Address'), { target: { value: 'https://ntfy.example.com/new' } });
    fireEvent.click(screen.getByRole('button', { name: 'Send a test message' }));
    expect(await screen.findByText('Test message sent. Check that it arrived.')).toBeInTheDocument();
    const body = JSON.parse(fetchMock.mock.calls[0][1].body as string) as Record<string, string>;
    expect(body).toEqual({ format: 'ntfy', webhook_url: 'https://ntfy.example.com/new' });

    fireEvent.click(within(messages).getByRole('button', { name: 'Save settings' }));
    expect(router.put).toHaveBeenCalledWith(
        '/settings/messages',
        { enabled: true, format: 'ntfy', webhook_url: 'https://ntfy.example.com/new', clear_address: false },
        expect.anything(),
    );
    vi.unstubAllGlobals();
});

test('messages are off without an address, and the test needs one', () => {
    render(<Server status={status} messages={noMessages} oidc={oidc} version="development" update={update} />);
    expect(section('Messages')).toHaveTextContent('Off');
    expect(screen.getByRole('button', { name: 'Send a test message' })).toBeDisabled();
});

test("says without opening Messages that the last one wasn't delivered", () => {
    render(
        <Server
            status={{
                ...status,
                messages: {
                    on: true,
                    last_delivery: {
                        at: '2026-12-27T03:00:00Z',
                        ok: false,
                        reason: 'The address answered with status 401.',
                    },
                },
            }}
            messages={{ enabled: true, format: 'ntfy', host: 'ntfy.home.lan', has_address: true }}
            oidc={oidc}
            version="development"
            update={update}
        />,
    );
    const messages = section('Messages');
    expect(messages.querySelector('summary')).toHaveTextContent("The last one wasn't delivered");
    expect(messages).toHaveTextContent('The address answered with status 401.');
});
