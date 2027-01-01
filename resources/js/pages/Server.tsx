import { AdminHeader } from '@/components/AdminHeader';
import { type MessageSettings, MessagesSection } from '@/components/MessagesSection';
import { ServerHealth, type ServerStatus } from '@/components/ServerHealth';
import { type OIDCSettings, SingleSignOnSection } from '@/components/SingleSignOnSection';
import { UpdateNotice, type UpdateStatus, VersionLine } from '@/components/VersionStatus';
import { appLayout } from '@/layouts/AppLayout';

interface Props {
    status: ServerStatus;
    messages: MessageSettings;
    oidc: OIDCSettings;
    version: string;
    update: UpdateStatus;
}

export default function Server({ status, messages, oidc, version, update }: Props) {
    return (
        <>
            <AdminHeader active="server" />

            <ServerHealth status={status}>
                <UpdateNotice version={version} update={update} />
            </ServerHealth>

            <section className="mt-3 grid">
                <h2 className="mb-1">Settings</h2>
                <MessagesSection settings={messages} lastDelivery={status.messages.last_delivery} />
                <SingleSignOnSection oidc={oidc} />
            </section>

            <VersionLine version={version} update={update} />
        </>
    );
}

Server.layout = appLayout('admin');
