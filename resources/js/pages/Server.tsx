import { AdminHeader } from '@/components/AdminHeader';
import { type MessageSettings, MessagesSection } from '@/components/MessagesSection';
import { ServerHealth, type ServerStatus } from '@/components/ServerHealth';
import { type OIDCSettings, SingleSignOnSection } from '@/components/SingleSignOnSection';
import { UpdateNotice, type UpdateStatus, VersionRow } from '@/components/VersionStatus';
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

            {/* Narrow enough that what's at the right edge still belongs to the words at the left. */}
            <div className="grid w-full max-w-2xl grid-cols-1 gap-7">
                <ServerHealth status={status} version={<VersionRow version={version} update={update} />}>
                    <UpdateNotice version={version} update={update} />
                </ServerHealth>

                <section className="grid gap-1">
                    <h2>Settings</h2>
                    <div className="grid">
                        <MessagesSection settings={messages} lastDelivery={status.messages.last_delivery} />
                        <SingleSignOnSection oidc={oidc} />
                    </div>
                </section>
            </div>
        </>
    );
}

Server.layout = appLayout('admin');
