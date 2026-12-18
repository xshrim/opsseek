<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import FileUpload from '../../components/FileUpload.svelte';
  import RepositoryBundleGuide from './RepositoryBundleGuide.svelte';
  import { describeResourceError } from './resourceActions';
  import { uploadBundle } from './repositoryWorkflow';
  import type { Resource } from '../../lib/api';
  import type { RepositoryState } from './resourceDrafts';
  import type { RepositoryPreviewPayload } from './repositoryPreviewController';
  import type { EditorMetadata } from './resourceEditorRegistry';

  export let state: RepositoryState;
  export let metadata: EditorMetadata;
  export let onReset: () => void;
  export let onSaved: (
    resource: Resource,
    preview?: RepositoryPreviewPayload
  ) => Promise<void>;
  export let onPreview: () => void;
  const controller = new AbortController();
  const { signal } = controller;
  $: configured = Boolean(state.existingResource?.config.storage_key);
  $: invalid =
    state.configurationAttempted &&
    (!configured || Boolean(state.bundleFile && !state.bundleUploaded));
  onMount(() => {
    if (configured && !state.previewVisible && !state.bundleFile) onPreview();
  });
  onDestroy(() => {
    controller.abort();
    state.bundleUploading = false;
    state.bundleUploadProgress = null;
  });
  function changeFile() {
    onReset();
    state.bundleUploaded = false;
    state.bundleUploadStatus = '';
    state.previewBranches = [];
    state.selectedBranch = '';
    state.selectedCommit = '';
    if (!state.bundleFile && configured) onPreview();
  }
  async function upload() {
    if (!state.bundleFile || state.bundleUploading || state.previewBusy) return;
    onReset();
    state.bundleUploading = true;
    state.bundleUploadProgress = 0;
    state.bundleUploadStatus = '准备上传…';
    state.configurationAttempted = false;
    let uploaded = false;
    try {
      const existingId = state.editingResourceId;
      const { name, labels, subtype, scopeId: scope_id } = metadata;
      const fields = { name, labels, subtype, scope_id };
      const result = await uploadBundle(
        state.bundleFile,
        existingId
          ? { id: existingId }
          : { create: { ...fields, kind: 'Repository', config: {} } },
        (progress) => {
          if (signal.aborted) return;
          state.bundleUploadProgress = progress;
          state.bundleUploadStatus = `上传 ${Math.round(progress)}%`;
        },
        (phase) => {
          if (signal.aborted) return;
          state.bundleUploadStatus =
            {
              validating: '正在校验 Bundle…',
              merging: '正在合并 Bundle…',
              previewing: '正在生成仓库预览…'
            }[phase] ?? '正在处理 Bundle…';
        },
        signal
      );
      if (signal.aborted) return;
      uploaded = true;
      const saved = result.resource ?? state.existingResource;
      if (!saved) throw new Error('找不到上传后的仓库，请刷新列表。');
      state.selectedBranch = state.defaultBranch = result.branch;
      state.selectedCommit = result.commitID;
      state.bundleUploadStatus = '正在预览仓库内容…';
      await onSaved(
        {
          ...saved,
          config: {
            ...saved.config,
            storage_key: result.storageKey,
            storage_backend: result.storageBackend,
            default_branch: result.branch,
            endpoint: `${saved.id} [${result.branch}·${result.commitID}]`
          }
        },
        result.preview
      );
    } catch (error) {
      if (!signal.aborted)
        state.workflowError = describeResourceError(
          error,
          uploaded ? 'Bundle 已上传，但预览失败' : 'Bundle 上传失败'
        );
    } finally {
      if (!signal.aborted) {
        state.bundleUploading = false;
        state.bundleUploadProgress = null;
        state.bundleUploadStatus = state.previewVisible ? '完成' : '';
      }
    }
  }
</script>

<section
  class="repository-upload-section"
  class:invalid
  data-error={invalid ? '请上传 Bundle 文件。' : undefined}
>
  <header>
    <strong>上传 Bundle<i class="required-mark" aria-hidden="true">*</i></strong
    >
    <span class="repository-upload-note">
      {state.bundleUploading || state.bundleUploadStatus === '完成'
        ? state.bundleUploadStatus
        : state.previewBusy
          ? '正在预览仓库内容。'
          : configured && !state.bundleFile
            ? '已有 Bundle，可上传新文件替换。'
            : state.bundleUploaded
              ? 'Bundle 已上传。'
              : '选择或拖入 Bundle 文件。'}
      <RepositoryBundleGuide />
    </span>
  </header>
  <FileUpload
    bind:file={state.bundleFile}
    accept=".bundle,application/octet-stream"
    ariaLabel="选择 Git Bundle 文件"
    placeholder={state.bundleFile?.name ?? '选择或拖入 Bundle 文件'}
    showUploadButton
    uploading={state.bundleUploading}
    uploadProgress={state.bundleUploadProgress}
    uploadStatus={state.bundleUploadStatus}
    disabled={state.previewBusy}
    on:upload={() => void upload()}
    on:change={changeFile}
  />
</section>
