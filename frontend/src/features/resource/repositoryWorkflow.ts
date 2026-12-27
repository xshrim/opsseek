import {
  request,
  uploadWithProgressEvents,
  type Resource
} from '../../lib/api';
import { repositoryRevisionFromEndpoint } from './repositoryPreview';
import { createRepositoryState, type RepositoryState } from './resourceDrafts';
import type { RepositoryPreviewPayload } from './repositoryPreviewController';
export function repositoryProbeError(
  state: RepositoryState,
  form: string,
  scopeId: string
) {
  if (!scopeId) return '请选择资源级别';
  if (form === 'Git') return state.url.trim() ? '' : '请填写仓库地址';
  if (state.bundleUploading) return '请等待 Bundle 上传完成';
  if (
    state.draftId ||
    (state.existingResource?.config.storage_key && !state.bundleFile)
  )
    return '';
  return '请先上传 Bundle 文件';
}

export function repositoryBody(
  state: RepositoryState,
  form: string,
  existing: Resource | undefined
) {
  const id = state.editingResourceId;
  if (id && existing?.id !== id)
    throw new Error('原仓库不在当前资源列表中，请刷新后重试。');
  const { selectedBranch: branch, selectedCommit: commit } = state;
  if (form === 'Bundle') {
    if (!existing) throw new Error('请先上传 Bundle 文件。');
    return {
      config: {
        ...existing.config,
        ...(branch && commit
          ? { default_branch: branch, endpoint: `${id} [${branch}·${commit}]` }
          : {})
      }
    };
  }
  const url = state.url.trim();
  if (/^https?:\/\//i.test(url)) {
    let parsed: URL;
    try {
      parsed = new URL(url);
    } catch {
      throw new Error('仓库地址格式无效。');
    }
    if (parsed.username || parsed.password)
      throw new Error('Git 凭据不得写入 URL，请使用凭据字段。');
  }
  const username = state.username.trim(),
    password = state.password;
  return {
    config: {
      url,
      default_branch: state.defaultBranch.trim() || 'main',
      ...(branch && commit ? { endpoint: `${url} [${branch}·${commit}]` } : {})
    },
    ...(username || password
      ? {
          credential: {
            purpose: 'Git HTTPS 凭据',
            secret: JSON.stringify({ username, password })
          }
        }
      : {})
  };
}

export function draftsPath(id: string) {
  return id ? `api/v1/resources/${id}/drafts` : 'api/v1/repository/drafts';
}

export async function uploadBundle(
  file: File,
  id: string,
  onProgress: (value: number) => void,
  signal: AbortSignal
) {
  const body = new FormData();
  body.append('bundle', file);
  return uploadWithProgressEvents<{
    id: string;
    preview: RepositoryPreviewPayload;
  }>(draftsPath(id) + '/bundle', body, onProgress, () => {}, signal);
}
export function discardBundle(state: RepositoryState) {
  if (!state.draftId) return;
  const path = draftsPath(state.editingResourceId) + '/' + state.draftId;
  state.draftId = '';
  void request(path, { method: 'DELETE' }).catch(() => {}); // Server expiry also covers closed tabs.
}

export async function publishBundle(
  state: RepositoryState,
  fields: Record<string, unknown>
) {
  const body = new FormData();
  const id = state.editingResourceId;
  if (!id)
    body.append(
      'resource',
      JSON.stringify({
        ...fields,
        kind: 'Repository',
        form: 'Bundle',
        config: {}
      })
    );
  body.append('draft_id', state.draftId);
  const options = { method: 'POST', body };
  type Upload = {
    storage_key: string;
    storage_backend: string;
    default_branch: string;
    commit_id: string;
  };
  const { resource, upload } = id
    ? {
        resource: state.existingResource!,
        upload: await request<Upload>(`api/v1/resources/${id}/bundle`, options)
      }
    : await request<{ resource: Resource; upload: Upload }>(
        'api/v1/repository/bundles',
        options
      );
  state.draftId = '';
  state.bundleFile = null;
  state.editingResourceId = resource.id;
  state.existingResource = {
    ...resource,
    config: {
      ...resource.config,
      storage_key: upload.storage_key,
      storage_backend: upload.storage_backend,
      ...(!resource.config.endpoint
        ? {
            default_branch: upload.default_branch,
            endpoint: `${resource.id} [${upload.default_branch}·${upload.commit_id}]`
          }
        : {})
    }
  };
  return state.existingResource;
}

export function repositoryDraft(resource?: Resource) {
  const state = createRepositoryState();
  if (!resource) return state;
  state.existingResource = resource;
  state.editingResourceId = resource.id;
  state.url = String(resource.config.url ?? '');
  state.defaultBranch = String(resource.config.default_branch ?? 'main');
  const revision = repositoryRevisionFromEndpoint(
    resource.form ?? 'Git',
    state.url,
    String(resource.config.endpoint ?? '')
  );
  state.selectedBranch = revision.branch || state.defaultBranch;
  state.selectedCommit = revision.commitID;
  return state;
}

export function repositoryConfigurationError(
  state: RepositoryState,
  form: string
) {
  if (state.bundleUploading || state.previewBusy || state.revisionLoading)
    return '请等待仓库内容加载完成。';
  if (form === 'Git') {
    if (!state.url.trim() || !state.selectedBranch || !state.selectedCommit)
      return '请填写仓库地址并选择分支和 Commit ID。';
  } else if (
    !state.draftId &&
    (!state.existingResource?.config.storage_key || state.bundleFile)
  ) {
    return '请先上传 Bundle 文件。';
  }
  return state.previewVisible ? '' : '请先预览并确认仓库内容。';
}

export function applyRepositoryPreview(
  state: RepositoryState,
  preview: RepositoryPreviewPayload,
  directory = ''
) {
  const entries = preview.entries ?? [];
  if (directory) {
    const byPath = new Map(
      state.previewEntries.map((entry) => [entry.path, entry])
    );
    for (const entry of entries) byPath.set(entry.path, entry);
    state.previewEntries = [...byPath.values()];
    state.previewDirectories = [...state.previewDirectories, directory];
    return;
  }
  state.previewEntries = entries;
  state.previewDirectories = [''];
  state.previewBranches = preview.branches ?? state.previewBranches;
  state.selectedBranch = preview.default_branch || state.selectedBranch;
  state.selectedCommit = preview.commit_id || state.selectedCommit;
  if (state.selectedBranch) state.defaultBranch = state.selectedBranch;
  state.previewVisible = true;
  state.draftTest = { status: 'succeeded', message: '仓库内容读取通过' };
}
