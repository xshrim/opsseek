import { databaseCredentialComplete } from './resourceWorkflow';

type DatabaseDraftBase = {
  accessMode: 'direct' | 'agent';
  host: string;
  port: number;
  username: string;
  password: string;
  timeoutSeconds: number;
  mcpServerResourceId: string;
};

export type DatabaseResourceDraft =
  | (DatabaseDraftBase & {
      kind: 'PostgreSQL' | 'MySQL';
      database: string;
    })
  | (DatabaseDraftBase & {
      kind: 'MongoDB';
      authSource: string;
    })
  | (DatabaseDraftBase & {
      kind: 'Oracle';
      serviceName: string;
      sid: string;
      tls: boolean;
    })
  | (DatabaseDraftBase & {
      kind: 'OceanBase';
      mode: 'mysql' | 'oracle';
      database: string;
      serviceName: string;
    });

export type DatabaseResourceBody = {
  name: string;
  form: 'Direct' | 'Agent';
  agent_ref: string | null;
  labels: Record<string, string>;
  credential: Record<string, unknown> | null | undefined;
  config: Record<string, unknown>;
};

export function databaseConfigurationComplete(
  draft: DatabaseResourceDraft,
  credentialConfigured: boolean,
  editing: boolean
) {
  if (draft.accessMode === 'agent' && !draft.mcpServerResourceId) return false;
  if (draft.accessMode === 'agent' && !draft.host.trim()) return true;
  if (
    !draft.host.trim() ||
    !databaseCredentialComplete(
      draft.username,
      draft.password,
      credentialConfigured,
      editing
    )
  ) {
    return false;
  }

  switch (draft.kind) {
    case 'PostgreSQL':
    case 'MySQL':
      return Boolean(draft.database.trim());
    case 'MongoDB':
      return true;
    case 'Oracle':
      return Boolean(
        (draft.serviceName.trim() || draft.sid.trim()) &&
        !(draft.serviceName.trim() && draft.sid.trim())
      );
    case 'OceanBase':
      return draft.mode !== 'mysql' || Boolean(draft.database.trim());
  }
}

export function buildDatabaseResourceBody(
  draft: DatabaseResourceDraft,
  name: string,
  labels: Record<string, string>,
  stageCredential: (
    purpose: string,
    secret: string
  ) => Record<string, unknown> | null
): DatabaseResourceBody {
  const host = draft.host.trim();
  const agent = draft.accessMode === 'agent';
  const secret =
    draft.username.trim() && draft.password
      ? stageCredential(
          `${draft.kind} 数据库凭据`,
          JSON.stringify({
            username: draft.username.trim(),
            password: draft.password
          })
        )
      : undefined;

  let config: Record<string, unknown> = {};
  if (!agent || host) {
    switch (draft.kind) {
      case 'PostgreSQL':
      case 'MySQL':
        config = {
          host,
          port: Number(draft.port),
          database: draft.database.trim(),
          timeout_seconds: Number(draft.timeoutSeconds)
        };
        break;
      case 'MongoDB':
        config = {
          host,
          port: Number(draft.port),
          auth_source: draft.authSource.trim(),
          timeout_seconds: Number(draft.timeoutSeconds)
        };
        break;
      case 'Oracle':
        config = {
          host,
          port: Number(draft.port),
          service_name: draft.serviceName.trim(),
          sid: draft.sid.trim(),
          tls: draft.tls,
          timeout_seconds: Number(draft.timeoutSeconds)
        };
        break;
      case 'OceanBase':
        config = {
          host,
          port: Number(draft.port),
          mode: draft.mode,
          database: draft.database.trim(),
          service_name: draft.serviceName.trim(),
          timeout_seconds: Number(draft.timeoutSeconds)
        };
        break;
    }
  }

  return {
    name,
    form: agent ? 'Agent' : 'Direct',
    agent_ref: agent ? draft.mcpServerResourceId : null,
    labels,
    credential: secret,
    config
  };
}
