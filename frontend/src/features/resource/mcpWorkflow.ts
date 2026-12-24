import { mcpSecret, testDraftMCPConnection } from './resourceActions';
import type { McpState } from './resourceDrafts';
import {
  dockerTLSValueForSave,
  mcpConfigForSave,
  mcpConfigurationValid,
  normalizeHTTPAddress,
  parseMCPHeaders
} from './resourceWorkflow';

export function mcpDraftConfigurationValid(state: McpState) {
  return mcpConfigurationValid(
    state.transport,
    state.url,
    state.requestHeaders
  );
}

export function mcpDraftConfig(state: McpState) {
  return mcpConfigForSave({
    transport: state.transport,
    url: state.url,
    toolAllowlist: state.toolAllowlist,
    timeoutSeconds: state.timeoutSeconds,
    maxResponseBytes: state.maxResponseBytes
  });
}

export function mcpHeaderCount(state: McpState) {
  try {
    return Object.keys(parseMCPHeaders(state.requestHeaders)).length;
  } catch {
    return 0;
  }
}

export function mcpHeadersError(state: McpState) {
  try {
    parseMCPHeaders(state.requestHeaders);
    return '';
  } catch (error) {
    return error instanceof Error ? error.message : '请求 Header 格式无效。';
  }
}

export function mcpCredentialInput(state: McpState) {
  const headers = parseMCPHeaders(state.requestHeaders);
  return {
    token: state.token.trim(),
    headers,
    tls_ca: state.tlsCA.trim() ? dockerTLSValueForSave(state.tlsCA) : '',
    tls_cert: state.tlsCert.trim() ? dockerTLSValueForSave(state.tlsCert) : '',
    tls_key: state.tlsKey.trim() ? dockerTLSValueForSave(state.tlsKey) : '',
    tls_skip_verify: state.tlsSkipVerify
  };
}

export async function createMcpCredential(
  state: McpState,
  scopeSelected: boolean
) {
  const input = mcpCredentialInput(state);
  if (
    !scopeSelected ||
    (!input.token &&
      Object.keys(input.headers).length === 0 &&
      !input.tls_ca &&
      !input.tls_cert &&
      !input.tls_key &&
      !input.tls_skip_verify)
  )
    return '';
  return mcpSecret(input.token, input.headers, {
    tls_ca: input.tls_ca,
    tls_cert: input.tls_cert,
    tls_key: input.tls_key,
    tls_skip_verify: input.tls_skip_verify
  });
}

export async function saveMcpCredential(state: McpState) {
  const input = mcpCredentialInput(state);
  return mcpSecret(input.token, input.headers, {
    tls_ca: input.tls_ca,
    tls_cert: input.tls_cert,
    tls_key: input.tls_key,
    tls_skip_verify: input.tls_skip_verify
  });
}

export function mcpConnectionTestInput(state: McpState) {
  const credentials = mcpCredentialInput(state);
  return {
    transport: state.transport,
    url: normalizeHTTPAddress(state.url),
    token: credentials.token,
    request_headers: credentials.headers,
    tool_allowlist: state.toolAllowlist
      .split(/[\n,]/)
      .map((item) => item.trim())
      .filter(Boolean),
    timeout_seconds: Number(state.timeoutSeconds),
    max_response_bytes: Number(state.maxResponseBytes),
    tls_ca: credentials.tls_ca,
    tls_cert: credentials.tls_cert,
    tls_key: credentials.tls_key,
    tls_skip_verify: credentials.tls_skip_verify
  };
}

export function testMcpDraft(state: McpState) {
  return testDraftMCPConnection(mcpConnectionTestInput(state));
}
