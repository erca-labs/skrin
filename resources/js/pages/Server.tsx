import { AdminHeader } from '@/components/AdminHeader';
import { type MessageSettings, MessagesSection } from '@/components/MessagesSection';
import { ServerHealth, type ServerStatus } from '@/components/ServerHealth';
import { type OIDCSettings, SingleSignOnSection } from '@/components/SingleSignOnSection';
import { appLayout } from '@/layouts/AppLayout';

interface Props {
    status: ServerStatus;
    messages: MessageSettings;
    oidc: OIDCSettings;
    version: string;
}

export default function Server({ status, messages, oidc, version }: Props) {
    return (
        <>
            <AdminHeader active="server" />

            <ServerHealth status={status} />

            <section className="mt-3 grid">
                <h2 className="mb-1">Settings</h2>
                <MessagesSection settings={messages} lastDelivery={status.messages.last_delivery} />
                <SingleSignOnSection oidc={oidc} />
            </section>

            <p className="text-sm text-muted-foreground">Version {version}</p>
        </>
    );
}

Server.layout = appLayout('admin');
