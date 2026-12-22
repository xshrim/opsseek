<script lang="ts">
  import ResourceUpdated from './ResourceUpdated.svelte';
  import { onDestroy } from 'svelte';
  import { request, type Resource } from '../../lib/api';
  import {
    createRepositoryPreviewController,
    type RepositoryPreviewPayload
  } from './repositoryPreviewController';
  import { repositoryRevisionFromEndpoint } from './repositoryPreview';
  import { resourceEndpointFor } from './resourceCatalog';
  import RepositoryPreviewContent from './RepositoryPreviewContent.svelte';
  import type {
    RepositoryBranchRevision,
    RepositoryPreviewEntry
  } from './repositoryPreview';

  export let resource: Resource;
  export let canUpdate = false;
  export let formatDate: (value: string) => string = (value) => value || '—';
  const previewController = createRepositoryPreviewController();
  let previewResourceID = '';
  let busy = false;
  let failed = false;
  let failureReason = '';
  let previewEntries: RepositoryPreviewEntry[] = [];
  let branches: RepositoryBranchRevision[] = [];
  let loadedDirectories: string[] = [];
  let selectedBranch = '';
  let selectedCommit = '';
  $: isBundle = String(resource.form ?? '').toLowerCase() === 'bundle';
  $: savedRevision = repositoryRevisionFromEndpoint(
    resource.form ?? '',
    String(resource.config?.url ?? ''),
    String(resource.config?.endpoint ?? '')
  );

  async function preview(
    branch = selectedBranch,
    commitID = selectedCommit,
    directory = ''
  ) {
    await previewController.preview(
      (signal) =>
        request<RepositoryPreviewPayload>(
          `api/v1/resources/${resource.id}/repository/tree?${new URLSearchParams({ branch, commit_id: commitID, directory })}`,
          { signal }
        ),
      directory,
      {
        onStart: (path) => {
          busy = true;
          failed = false;
          failureReason = '';
          if (!path) {
            previewEntries = [];
            loadedDirectories = [];
          }
        },
        onSuccess: (data, path) => {
          const entries = Array.isArray(data.entries) ? data.entries : [];
          if (path) {
            const existing = new Set(previewEntries.map((entry) => entry.path));
            previewEntries = [
              ...previewEntries,
              ...entries.filter((entry) => !existing.has(entry.path))
            ];
            loadedDirectories = [...loadedDirectories, path];
          } else {
            previewEntries = entries;
            loadedDirectories = [''];
          }
          branches = Array.isArray(data.branches) ? data.branches : [];
          selectedBranch = String(data.default_branch ?? '');
          selectedCommit = String(data.commit_id ?? '');
        },
        onError: (error) => {
          failed = true;
          failureReason =
            error instanceof Error
              ? error.message
              : '仓库预览失败，请稍后重试。';
        },
        onFinish: () => {
          busy = false;
        }
      }
    );
  }

  async function selectRevision(
    event: CustomEvent<{ branch: string; commitID: string }>
  ) {
    const { branch, commitID } = event.detail;
    if (!branch || !commitID || busy) return;
    await preview(branch, commitID);
  }

  $: if (resource.id !== previewResourceID) {
    previewResourceID = resource.id;
    branches = [];
    selectedBranch = '';
    selectedCommit = '';
    void preview();
  }
  onDestroy(() => previewController.cancel());
</script>

<div class="provider-resource-details">
  <div class="provider-resource-meta">
    <div><span>仓库类型</span><strong>{resource.form ?? '—'}</strong></div>
    <div>
      <span>资源端点</span><strong>{resourceEndpointFor(resource)}</strong>
    </div>
    <div>
      <span>当前分支</span><strong
        >{savedRevision.branch ||
          String(resource.config?.default_branch ?? '—')}</strong
      >
    </div>
    <div>
      <span>当前 CommitID</span><strong>{savedRevision.commitID || '—'}</strong>
    </div>
    {#if isBundle}
      <div>
        <span>存储后端</span><strong
          >{String(resource.config?.storage_backend ?? '—')}</strong
        >
      </div>
      <div>
        <span>存储标识</span><strong
          >{String(resource.config?.storage_key ?? '—')}</strong
        >
      </div>
      <div>
        <span>Bundle 状态</span><strong
          >{resource.config?.storage_key ? '已上传' : '未上传'}</strong
        >
      </div>
    {:else}
      <div>
        <span>仓库地址</span><strong
          >{String(resource.config?.url ?? '—')}</strong
        >
      </div>
      <div>
        <span>连接凭据</span><strong
          >{resource.credential_configured ? '已配置' : '未配置'}</strong
        >
      </div>
    {/if}
    <ResourceUpdated {resource} {formatDate} />
  </div>
</div>
<RepositoryPreviewContent
  {branches}
  bind:selectedBranch
  bind:selectedCommit
  {busy}
  {failed}
  {failureReason}
  entries={previewEntries}
  {loadedDirectories}
  revisionEditable={canUpdate}
  showRefresh
  subtitle="切换版本仅用于预览，不修改资源配置"
  on:refresh={() => void preview()}
  on:revisionchange={selectRevision}
  on:directoryopen={(event) =>
    void preview(selectedBranch, selectedCommit, event.detail.path)}
/>
