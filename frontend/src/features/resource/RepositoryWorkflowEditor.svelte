<script lang="ts">
  import { onDestroy, tick } from 'svelte';
  import { request, type Resource } from '../../lib/api';
  import RepositoryConnectionStep from './RepositoryConnectionStep.svelte';
  import RepositoryPreviewContent from './RepositoryPreviewContent.svelte';
  import RepositoryBundleUpload from './RepositoryBundleUpload.svelte';
  import RepositoryReviewStep from './RepositoryReviewStep.svelte';
  import {
    createRepositoryPreviewController,
    type RepositoryPreviewPayload
  } from './repositoryPreviewController';
  import type { RepositoryBranchRevision } from './repositoryPreview';
  import { applyRepositoryPreview } from './repositoryWorkflow';
  import { describeResourceError } from './resourceActions';
  import { reviewStatus } from './draftConnection';
  import type { RepositoryState } from './resourceDrafts';
  import type { EditorMetadata } from './resourceEditorRegistry';

  export let state: RepositoryState;
  export let metadata: EditorMetadata;
  export let scopeSummary: string;
  export let review: boolean;
  export let onUploaded: (resource: Resource) => void;
  export let onNotice: (message: string) => void;
  const controller = createRepositoryPreviewController();
  let disposed = false;
  $: subtype = metadata.subtype;
  onDestroy(() => {
    disposed = true;
    controller.cancel();
    state.previewBusy = false;
    state.revisionLoading = false;
  });

  function savedId() {
    return subtype === 'Bundle' ||
      (state.existingResource?.config.url === state.url.trim() &&
        !state.username.trim() &&
        !state.password)
      ? state.editingResourceId
      : '';
  }
  function gitInput() {
    return {
      subtype,
      url: state.url.trim(),
      username: state.username.trim(),
      password: state.password
    };
  }
  function invalidate() {
    controller.cancel();
    state.previewBusy = false;
    state.revisionLoading = false;
    state.previewVisible = false;
    state.previewMessage = '';
    state.workflowError = '';
    state.previewEntries = [];
    state.previewDirectories = [];
    state.draftTest = null;
  }
  async function changeConnection() {
    invalidate();
    state.previewBranches = [];
    state.selectedBranch = '';
    state.selectedCommit = '';
    await tick();
    if (!disposed) queueRevisions();
  }
  function queueRevisions() {
    if (!state.url.trim() || state.previewVisible) return;
    const id = savedId();
    const body = JSON.stringify(gitInput());
    controller.scheduleRevisions(
      (signal) =>
        id
          ? request<RepositoryBranchRevision[]>(
              `api/v1/resources/${id}/repository/revisions`,
              { signal }
            )
          : request<RepositoryBranchRevision[]>('api/v1/repository/revisions', {
              method: 'POST',
              body,
              signal
            }),
      {
        onStart: () => {
          state.revisionLoading = true;
          state.previewMessage = '';
        },
        onSuccess: (branches) => {
          state.previewBranches = branches;
          const branch =
            branches.find((item) => item.branch === state.selectedBranch) ??
            branches.find((item) => item.is_default) ??
            branches[0];
          if (!branch) return;
          if (state.selectedBranch !== branch.branch || !state.selectedCommit)
            state.selectedCommit = branch.commits[0] ?? '';
          state.defaultBranch = state.selectedBranch = branch.branch;
        },
        onError: () => {
          state.previewMessage = '读取仓库版本失败，请检查地址和凭据后重试。';
        },
        onFinish: () => (state.revisionLoading = false)
      }
    );
  }
  function preview(directory = '') {
    if (
      disposed ||
      state.previewBusy ||
      state.revisionLoading ||
      (directory && state.previewDirectories.includes(directory))
    )
      return;
    const id = savedId();
    if (subtype === 'Bundle' && !id) return;
    const query = {
      branch: state.selectedBranch || state.defaultBranch,
      commit_id: state.selectedCommit,
      directory
    };
    if (!directory) invalidate();
    return controller.preview(
      (signal) =>
        id
          ? request<RepositoryPreviewPayload>(
              `api/v1/resources/${id}/repository/tree?${new URLSearchParams(query)}`,
              { signal }
            )
          : request<RepositoryPreviewPayload>('api/v1/repository/preview', {
              method: 'POST',
              body: JSON.stringify({ ...gitInput(), ...query }),
              signal
            }),
      directory,
      {
        onStart: () => {
          state.previewBusy = true;
          state.previewMessage = '';
        },
        onSuccess: (result, path) => {
          applyRepositoryPreview(state, result, path);
          state = state;
        },
        onError: (error) => {
          state.previewMessage = describeResourceError(error, '仓库预览失败');
        },
        onFinish: () => (state.previewBusy = false)
      }
    );
  }
  function changeRevision(
    event: CustomEvent<{ branch: string; commitID: string }>
  ) {
    invalidate();
    state.defaultBranch = state.selectedBranch = event.detail.branch;
    state.selectedCommit = event.detail.commitID;
    if (subtype === 'Bundle') void preview();
  }
  async function bundleSaved(
    resource: Resource,
    result?: RepositoryPreviewPayload
  ) {
    state.existingResource = resource;
    state.editingResourceId = resource.id;
    state.bundleUploaded = true;
    onUploaded(resource);
    if (result) {
      applyRepositoryPreview(state, result);
      state = state;
    } else await preview();
    if (!disposed && state.previewVisible)
      onNotice(`Repository“${resource.name}”Bundle 上传并预览完成`);
  }
</script>

{#if review}
  <RepositoryReviewStep
    resourceName={metadata.name}
    {subtype}
    url={state.url}
    defaultBranch={state.defaultBranch}
    commitID={state.selectedCommit}
    credentialConfigured={Boolean(
      state.username.trim() ||
      state.password ||
      state.existingResource?.credential_configured
    )}
    {scopeSummary}
    labelsConfigured={Object.keys(metadata.labels).length > 0}
    bundleConfigured={Boolean(state.existingResource?.config.storage_key)}
    storageBackend={String(
      state.existingResource?.config.storage_backend ?? ''
    )}
    {...reviewStatus(state.draftTest)}
  />
{:else}
  {#if subtype === 'Git'}
    <RepositoryConnectionStep
      bind:url={state.url}
      bind:username={state.username}
      bind:password={state.password}
      credentialConfigured={Boolean(
        state.existingResource?.credential_configured
      )}
      editing={Boolean(state.editingResourceId)}
      defaultBranch={state.defaultBranch}
      branches={state.previewBranches}
      selectedBranch={state.selectedBranch}
      selectedCommit={state.selectedCommit}
      loadingRevisions={state.revisionLoading}
      previewBusy={state.previewBusy}
      configurationAttempted={state.configurationAttempted}
      on:revisionsneeded={queueRevisions}
      on:revisionchange={changeRevision}
      on:preview={() => void preview()}
      on:input={changeConnection}
    />
  {:else}
    <RepositoryBundleUpload
      bind:state
      {metadata}
      onPreview={() => void preview()}
      onReset={invalidate}
      onSaved={bundleSaved}
    />
  {/if}
  <RepositoryPreviewContent
    title="仓库预览"
    subtitle={subtype === 'Bundle'
      ? '可在右侧选择分支和 commit'
      : '选择分支和 commit 后点击预览'}
    entries={state.previewEntries}
    loadedDirectories={state.previewDirectories}
    branches={state.previewBranches}
    selectedBranch={state.selectedBranch}
    selectedCommit={state.selectedCommit}
    revisionEditable={state.previewVisible}
    showRefresh={subtype === 'Git'
      ? Boolean(state.selectedCommit)
      : Boolean(
          state.editingResourceId && (!state.bundleFile || state.bundleUploaded)
        )}
    refreshLabel="刷新"
    showRevisionSelector={subtype !== 'Git'}
    showPreviewArea={state.previewVisible ||
      state.previewBusy ||
      state.bundleUploading ||
      Boolean(state.previewMessage)}
    busy={state.previewBusy || state.bundleUploading}
    busyMessage={state.bundleUploading
      ? state.bundleUploadStatus || '正在处理 Bundle…'
      : '正在预览仓库内容…'}
    failed={Boolean(state.previewMessage)}
    on:refresh={() => void preview()}
    on:revisionchange={changeRevision}
    on:directoryopen={(event) => void preview(event.detail.path)}
  />
{/if}
