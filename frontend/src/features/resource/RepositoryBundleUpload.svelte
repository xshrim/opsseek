<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import FileUpload from '../../components/FileUpload.svelte';
  import RepositoryBundleGuide from './RepositoryBundleGuide.svelte';
  import { describeResourceError } from './resourceActions';
  import { uploadBundle, discardBundle } from './repositoryWorkflow';
  import type { RepositoryState } from './resourceDrafts';
  import type { RepositoryPreviewPayload } from './repositoryPreviewController';

  export let state: RepositoryState;
  export let onReset: () => void;
  export let onStaged: (preview: RepositoryPreviewPayload) => void;
  export let onPreview: () => void;
  const controller = new AbortController();
  const { signal } = controller;
  $: configured = Boolean(
    state.draftId || state.existingResource?.config.storage_key
  );
  $: invalid =
    state.configurationAttempted &&
    (!configured || Boolean(state.bundleFile && !state.draftId));
  onMount(() => {
    if (configured && !state.previewVisible && !state.bundleFile) onPreview();
  });
  onDestroy(() => {
    controller.abort();
    discardBundle(state);
    state.bundleUploading = false;
    state.bundleUploadProgress = null;
  });
  function changeFile() {
    onReset();
    discardBundle(state);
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
    try {
      discardBundle(state);
      const result = await uploadBundle(
        state.bundleFile,
        state.editingResourceId,
        (progress) => {
          if (signal.aborted) return;
          state.bundleUploadProgress = progress;
          state.bundleUploadStatus =
            progress >= 100
              ? '正在校验并预览…'
              : `上传 ${Math.round(progress)}%`;
        },
        signal
      );
      if (signal.aborted) return;
      state.draftId = result.id;
      onStaged(result.preview);
    } catch (error) {
      if (!signal.aborted)
        state.workflowError = describeResourceError(error, 'Bundle 上传失败');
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
            : state.draftId
              ? 'Bundle 已上传。'
              : ''}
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
