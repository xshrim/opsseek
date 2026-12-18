import { describe, expect, it, vi } from 'vitest';
import type { Resource } from '../../lib/api';
import { resourceEditorFor } from './resourceEditorRegistry';
import {
  resourceCategoryOptions,
  resourceSchemaForSelection
} from './resourceCatalog';
import {
  applyRepositoryPreview,
  repositoryConfigurationError,
  repositoryDraft
} from './repositoryWorkflow';

const existing: Resource = {
  kind: 'Host',
  id: 'id',
  scope_id: 'scope',
  name: 'demo',
  status: 'active',
  schema_version: 1,
  labels: {},
  config: {},
  created_at: '',
  updated_at: ''
};
describe('resource editor registry', () => {
  it('starts isolated drafts for every specialized editor and restores edit IDs', () => {
    const kinds = Object.keys(resourceCategoryOptions).filter((kind) =>
      resourceEditorFor(kind)
    );
    expect(kinds).toHaveLength(18);
    for (const kind of kinds) {
      const factory = resourceEditorFor(kind);
      for (const subtype of resourceCategoryOptions[kind]) {
        const fresh = factory?.({ subtype });
        const edited = factory?.({
          subtype,
          resource: { ...existing, kind, subtype, agent_ref: 'mcp' }
        });
        expect(fresh?.state.editingResourceId, kind).toBe('');
        expect(edited?.state.editingResourceId, kind).toBe('id');
        expect(fresh?.state).not.toBe(edited?.state);
        if (fresh && 'accessMode' in fresh.state)
          expect(fresh.state.accessMode).toBe(subtype.toLowerCase());
        if (edited && 'mcpResourceId' in edited.state)
          expect(edited.state.mcpResourceId).toBe('mcp');
      }
    }
  });
  it('resolves the catalog spelling and keeps unknown schemas isolated', () => {
    expect(resourceEditorFor('ElasticSearch')).toBe(
      resourceEditorFor('Elasticsearch')
    );
    expect(resourceEditorFor('constructor')).toBeUndefined();
    expect(resourceEditorFor('KnowledgeBase')).toBeUndefined();
    expect(
      resourceSchemaForSelection(
        [
          {
            kind: 'Host',
            id: '1',
            name: 'host',
            description: '',
            icon: '',
            status: 'active',
            version: 1,
            schema: {}
          }
        ],
        'Other',
        'Direct'
      )
    ).toBeNull();
  });
  it.each([
    'TongRDS',
    'Redis',
    'PostgreSQL',
    'Kafka',
    'Docker',
    'Host',
    'Kubernetes'
  ])('creates %s via Agent and routes updates by id', async (kind) => {
    const create = vi.fn().mockResolvedValue(existing);
    const update = vi.fn().mockResolvedValue(existing);
    const metadata = {
      name: 'new',
      labels: {},
      scopeId: 'level',
      subtype: 'Agent'
    };
    for (const resource of [
      undefined,
      { ...existing, kind, subtype: 'Agent' }
    ]) {
      const editor = resourceEditorFor(kind)?.({ subtype: 'Agent', resource });
      if (!editor || !('mcpResourceId' in editor.state)) throw Error(kind);
      expect(editor.valid([])).toBe(false);
      editor.state.mcpResourceId = 'ref';
      expect(editor.valid([{ ...existing, id: 'ref', kind: 'MCP' }])).toBe(
        true
      );
      await editor.save(metadata, { create, update });
    }
    const body = {
      scope_id: 'level',
      name: 'new',
      subtype: 'Agent',
      agent_ref: 'ref'
    };
    expect(create).toHaveBeenCalledWith(
      expect.objectContaining({ ...body, kind })
    );
    expect(update).toHaveBeenCalledWith('id', expect.objectContaining(body));
  });
  it('preserves the selected revision while loading a directory and blocks a pending replacement', () => {
    const state = repositoryDraft({
      ...existing,
      kind: 'Repository',
      subtype: 'Bundle',
      config: { storage_key: 'key' }
    });
    applyRepositoryPreview(state, {
      default_branch: 'work',
      commit_id: 'pinned',
      entries: [{ path: 'src', type: 'directory' }]
    });
    applyRepositoryPreview(
      state,
      {
        entries: [
          { path: 'src', type: 'directory' },
          { path: 'src/file', type: 'file' }
        ]
      },
      'src'
    );
    expect(state).toMatchObject({
      selectedBranch: 'work',
      selectedCommit: 'pinned',
      previewDirectories: ['', 'src']
    });
    expect(state.previewEntries).toHaveLength(2);
    expect(repositoryConfigurationError(state, 'Bundle')).toBe('');
    state.bundleFile = new File(['contents'], 'new.bundle');
    expect(repositoryConfigurationError(state, 'Bundle')).toContain('上传');
  });
});

it('uses one snapshot request for both MCP connection status and tools', async () => {
  const { api } = await import('../../lib/api');
  const { loadResourceConnection } = await import('./resourceData');
  const snapshots = vi.spyOn(api, 'mcpSnapshots').mockResolvedValue([
    {
      id: 'snap',
      server_resource_id: 'id',
      scope_id: 'scope',
      protocol_version: '',
      server_name: 'server',
      server_version: '',
      content_hash: '',
      tools: [],
      status: 'succeeded',
      created_at: '',
      untrusted: true
    }
  ]);
  try {
    const result = await loadResourceConnection(
      { ...existing, kind: 'MCP' },
      new AbortController().signal
    );
    expect(snapshots).toHaveBeenCalledOnce();
    expect(result.check?.id).toBe('snap');
    expect(result.snapshots?.[0].id).toBe('snap');
  } finally {
    snapshots.mockRestore();
  }
});
