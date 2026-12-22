import { uploadWithProgressEvents, type Resource } from '../../lib/api';
import { repositoryRevisionFromEndpoint } from './repositoryPreview';
import { createRepositoryState, type RepositoryState } from './resourceDrafts';
import type { RepositoryPreviewPayload } from './repositoryPreviewController';
type BundleUploadPayload = {
  commit_id?: string;
  default_branch?: string;
  storage_key?: string;
  storage_backend?: string;
  preview?: RepositoryPreviewPayload;
};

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
      throw new Error('Git 仓库 URL 格式无效。');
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

export function bundleUploadResult(data: {
  commit_id?: string;
  default_branch?: string;
  storage_key?: string;
  storage_backend?: string;
}) {
  const commitID = String(data.commit_id ?? '');
  if (!commitID) throw new Error('Bundle 上传成功，但未返回 commit ID。');
  const branch = String(data.default_branch ?? '');
  if (!branch) throw new Error('Bundle 上传成功，但未返回默认分支。');
  const storageKey = String(data.storage_key ?? '');
  const storageBackend = String(data.storage_backend ?? '');
  if (!storageKey || !storageBackend)
    throw new Error('Bundle 上传成功，但未返回存储元数据。');
  return { branch, commitID, storageKey, storageBackend };
}

export async function uploadBundle(
  file: File,
  target: { id: string } | { create: Record<string, unknown> },
  onProgress: (value: number) => void,
  onPhase: (phase: string) => void,
  signal: AbortSignal
) {
  const body = new FormData();
  if ('id' in target) {
    body.append('bundle', file);
    const data = await uploadWithProgressEvents<BundleUploadPayload>(
      `api/v1/resources/${target.id}/bundle`,
      body,
      onProgress,
      onPhase,
      signal
    );
    return {
      resource: undefined,
      ...bundleUploadResult(data),
      preview: data.preview
    };
  }
  body.append('resource', JSON.stringify(target.create));
  body.append('bundle', file);
  const data = await uploadWithProgressEvents<{
    resource?: Resource;
    upload?: BundleUploadPayload;
  }>('api/v1/repository/bundles', body, onProgress, onPhase, signal);
  if (!data.resource?.id || !data.upload)
    throw new Error('Bundle 上传成功，但未返回资源信息。');
  return {
    resource: data.resource,
    ...bundleUploadResult(data.upload),
    preview: data.upload.preview
  };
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
    !state.existingResource?.config.storage_key ||
    (state.bundleFile && !state.bundleUploaded)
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
