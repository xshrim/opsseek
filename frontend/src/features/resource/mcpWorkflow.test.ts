import { describe, expect, it } from 'vitest';
import { createMcpState } from './resourceDrafts';
import {
  mcpConnectionTestInput,
  mcpDraftConfig,
  mcpDraftConfigurationValid,
  mcpHeaderCount,
  mcpHeadersError
} from './mcpWorkflow';

describe('mcp workflow helpers', () => {
  it('normalizes the draft once for both save and test requests', () => {
    const state = createMcpState();
    state.url = 'https://mcp.example.test/server';
    state.requestHeaders = 'Authorization: Bearer token\nX-Tenant: ops';
    state.toolAllowlist = 'list,\n inspect';
    state.timeoutSeconds = 30;

    expect(mcpDraftConfigurationValid(state)).toBe(true);
    expect(mcpHeaderCount(state)).toBe(2);
    expect(mcpDraftConfig(state)).toMatchObject({
      transport: 'streamable_http',
      url: 'https://mcp.example.test/server',
      tool_allowlist: ['list', 'inspect'],
      timeout_seconds: 30
    });
    expect(mcpConnectionTestInput(state)).toMatchObject({
      url: 'https://mcp.example.test/server',
      request_headers: {
        Authorization: 'Bearer token',
        'X-Tenant': 'ops'
      },
      tool_allowlist: ['list', 'inspect']
    });
  });

  it('reports invalid header input without throwing from the view helper', () => {
    const state = createMcpState();
    state.requestHeaders = 'invalid header';
    expect(mcpDraftConfigurationValid(state)).toBe(false);
    expect(mcpHeadersError(state)).toContain('Header');
  });
});
