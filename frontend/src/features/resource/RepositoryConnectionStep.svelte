<script lang="ts">
  import { onMount, createEventDispatcher } from 'svelte';
  import { Eye } from 'lucide-svelte';
  import FormField from '../../components/FormField.svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import PasswordInput from '../../components/PasswordInput.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import type { RepositoryBranchRevision } from './repositoryPreview';
  import { repositoryRevisionGroups } from './repositoryPreview';

  export let url = '';
  export let username = '';
  export let password = '';
  export let credentialConfigured = false;
  export let editing = false;

  export let defaultBranch = 'main';
  export let branches: RepositoryBranchRevision[] = [];
  export let selectedBranch = '';
  export let selectedCommit = '';
  export let loadingRevisions = false;
  export let previewBusy = false;
  export let configurationAttempted = false;
  const dispatch = createEventDispatcher<{
    input: void;
    revisionsneeded: void;
    revisionchange: { branch: string; commitID: string };
    preview: void;
  }>();
  $: revisionGroups = repositoryRevisionGroups(
    branches,
    selectedBranch,
    selectedCommit
  );

  onMount(() => {
    if (url.trim()) dispatch('revisionsneeded');
  });
</script>

<div class="git-config-row">
  <FormField
    className="git-url-field"
    label="仓库地址"
    required
    invalid={configurationAttempted && !url.trim()}
    invalidMessage="请填写仓库地址。"
  >
    <TextInput
      bind:value={url}
      type="text"
      placeholder="https://git.example.com/team/repo.git"
      on:input={() => dispatch('input')}
    />
  </FormField>
  <FormField label="HTTPS 用户名">
    <TextInput
      bind:value={username}
      autocomplete="username"
      placeholder={editing && credentialConfigured ? '留空以保留现有凭据' : ''}
      on:input={() => dispatch('input')}
    />
  </FormField>
  <FormField label="HTTPS Access Token">
    <PasswordInput
      bind:value={password}
      autocomplete="new-password"
      placeholder={editing && credentialConfigured ? '留空以保留现有凭据' : ''}
      ariaLabel="HTTPS Access Token"
      secretLabel="Access Token"
      on:input={() => dispatch('input')}
    />
  </FormField>
  <div class="git-revision-controls">
    <FormField
      label="默认分支"
      required
      invalid={configurationAttempted && (!selectedBranch || !selectedCommit)}
      invalidMessage="请选择默认分支和 Commit ID。"
    >
      <DropdownSelect
        groups={revisionGroups}
        group={selectedBranch || defaultBranch}
        value={selectedCommit}
        ariaLabel="选择默认分支和 Commit ID"
        placeholder={loadingRevisions
          ? '正在读取版本…'
          : '填写仓库地址以读取版本'}
        disabled={loadingRevisions || branches.length === 0}
        on:groupedchange={(event) =>
          dispatch('revisionchange', {
            branch: event.detail.group,
            commitID: event.detail.value
          })}
      />
    </FormField>
    <button
      class="secondary repository-preview-button"
      type="button"
      disabled={!url.trim() ||
        !selectedBranch ||
        !selectedCommit ||
        loadingRevisions ||
        previewBusy}
      on:click={() => dispatch('preview')}
    >
      <Eye size={14} aria-hidden="true" />{previewBusy ? '预览中…' : '预览'}
    </button>
  </div>
</div>

<style>
  .git-config-row {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    align-items: end;
    gap: 12px;
    min-width: 0;
  }
  .git-revision-controls {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: end;
    gap: 7px;
    min-width: 0;
  }
  .repository-preview-button {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 5px;
    flex: 0 0 auto;
    white-space: nowrap;
  }
  @media (max-width: 760px) {
    .git-config-row {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
