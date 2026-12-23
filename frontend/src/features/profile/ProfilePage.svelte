<script lang="ts">
  import { changedFields } from '../../lib/changes';
  import { Monitor, Moon, Sun, Upload } from 'lucide-svelte';
  import ModalDialog from '../../components/ModalDialog.svelte';
  import FormField from '../../components/FormField.svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import Switch from '../../components/Switch.svelte';
  import PasswordInput from '../../components/PasswordInput.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import {
    api,
    type RoleBinding,
    type User,
    type UserPreferences
  } from '../../lib/api';
  import { errorMessage as formatErrorMessage } from '../../lib/errorMessage';

  export let currentUser: User | null = null;
  export let avatarURL = '';
  export let preferences: UserPreferences;
  export let roleBindings: RoleBinding[] = [];
  export let scopeChoices: Array<{ id: string; type: string; name: string }> =
    [];
  export let onApplyTheme: () => void;
  export let onNotice: (message: string) => void;
  export let onError: (message: string) => void;
  export let onCancel: () => void = () => {};

  let profileDisplayName = '';
  let profileEmail = '';
  let profilePhone = '';
  let profileCurrentPassword = '';
  let profileNewPassword = '';
  let profileConfirmPassword = '';
  let avatarBusy = false;
  let busy = false;
  let pageSizeSelection = String(preferences.page_size);
  let autoLoadMoreSelection = preferences.auto_load_more;
  let observedPageSize = preferences.page_size;
  let profileUserID = '';
  let savedPreferences: UserPreferences = { ...preferences };

  $: if (currentUser?.id !== profileUserID) {
    profileUserID = currentUser?.id ?? '';
    profileDisplayName = currentUser?.name ?? '';
    profileEmail = currentUser?.email ?? '';
    profilePhone = currentUser?.phone ?? '';
    pageSizeSelection = String(preferences.page_size);
    autoLoadMoreSelection = preferences.auto_load_more;
    observedPageSize = preferences.page_size;
    profileCurrentPassword = '';
    profileNewPassword = '';
    profileConfirmPassword = '';
    savedPreferences = { ...preferences };
  }
  $: if (preferences.page_size !== observedPageSize) {
    observedPageSize = preferences.page_size;
    pageSizeSelection = String(preferences.page_size);
  }
  $: organizationRoles = roleBindings.map((binding) => ({
    ...binding,
    scope_name:
      scopeChoices.find((scope) => scope.id === binding.scope_id)?.name ??
      binding.scope_id
  }));

  function describeError(error: unknown, fallback: string) {
    return formatErrorMessage(error, fallback, {
      forbidden: '当前账号没有执行此操作的权限。',
      unauthorized: '会话已过期，请重新登录。'
    });
  }

  async function saveProfile() {
    if (!currentUser) return;
    busy = true;
    onError('');
    try {
      const currentUserChanges = changedFields(currentUser, {
        name: profileDisplayName,
        email: profileEmail,
        phone: profilePhone
      });
      currentUser = Object.keys(currentUserChanges).length
        ? await api.updateProfile(currentUserChanges)
        : currentUser;
      const savedPreferencesChanges = changedFields(savedPreferences, {
        theme: preferences.theme,
        sidebar_mode: preferences.sidebar_mode,
        sidebar_collapsed: preferences.sidebar_collapsed,
        page_size: Number(pageSizeSelection) as UserPreferences['page_size'],
        auto_load_more: autoLoadMoreSelection
      });
      preferences = Object.keys(savedPreferencesChanges).length
        ? await api.updatePreferences(savedPreferencesChanges)
        : savedPreferences;
      savedPreferences = { ...preferences };
      onApplyTheme();
      onNotice('个人中心配置已保存');
      onCancel();
    } catch (error) {
      onError(describeError(error, '个人中心配置保存失败'));
    } finally {
      busy = false;
    }
  }

  function selectTheme(theme: UserPreferences['theme']) {
    preferences = { ...preferences, theme };
    onApplyTheme();
    onError('');
  }

  async function changePassword() {
    if (profileNewPassword !== profileConfirmPassword) {
      onError('两次输入的新密码不一致。');
      return;
    }
    busy = true;
    onError('');
    try {
      currentUser = await api.changePassword({
        current_password: profileCurrentPassword,
        new_password: profileNewPassword
      });
      profileCurrentPassword = '';
      profileNewPassword = '';
      profileConfirmPassword = '';
      onNotice('密码已更新');
    } catch (error) {
      onError(describeError(error, '密码更新失败'));
    } finally {
      busy = false;
    }
  }

  async function uploadAvatar(event: Event) {
    const input = event.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    if (!file) return;
    if (
      !['image/jpeg', 'image/png'].includes(file.type) ||
      file.size > 1 << 20
    ) {
      onError('头像仅支持不超过 1 MiB 的 PNG 或 JPEG 图片。');
      input.value = '';
      return;
    }
    avatarBusy = true;
    onError('');
    try {
      preferences = await api.updateAvatar(file);
      savedPreferences = { ...preferences };
      onNotice('头像已更新');
    } catch (error) {
      onError(describeError(error, '头像上传失败'));
    } finally {
      avatarBusy = false;
      input.value = '';
    }
  }

  function cancel() {
    preferences = { ...savedPreferences };
    pageSizeSelection = String(preferences.page_size);
    autoLoadMoreSelection = preferences.auto_load_more;
    onApplyTheme();
    onCancel();
  }

  function scopeTypeLabel(type: string) {
    return { platform: '平台', team: '团队', project: '项目' }[type] ?? type;
  }
</script>

<ModalDialog
  size="large"
  dialogClass="profile-dialog"
  title="个人中心"
  description="管理账户信息、登录密码与界面偏好"
  confirmLabel="保存配置"
  busyLabel="正在保存"
  confirmForm="profile-dialog-form"
  {busy}
  contentInset={false}
  onCancel={cancel}
>
  <form id="profile-dialog-form" on:submit|preventDefault={saveProfile}>
    <section class="profile-section">
      <h3>基本信息</h3>
      <div class="profile-avatar-row">
        {#if avatarURL}
          <img
            src={avatarURL}
            alt="当前头像"
            class="profile-avatar avatar-image"
          />
        {:else}
          <span class="profile-avatar"
            >{(currentUser?.name || currentUser?.id || 'U')
              .slice(0, 1)
              .toUpperCase()}</span
          >
        {/if}
        <div class="profile-avatar-copy">
          <strong>{currentUser?.id}</strong>
          <label
            class="secondary-button upload-button"
            for="profile-avatar-upload"
            ><Upload
              size={15}
              strokeWidth={1.8}
              aria-hidden="true"
            />{avatarBusy ? '正在上传' : '更换头像'}</label
          >
        </div>
        <input
          id="profile-avatar-upload"
          class="visually-hidden"
          type="file"
          accept="image/png,image/jpeg"
          disabled={avatarBusy}
          on:change={uploadAvatar}
        />
      </div>
      <div class="profile-fields">
        <FormField label="用户名"
          ><TextInput
            value={currentUser?.id ?? ''}
            disabled
            ariaLabel="用户名"
          /></FormField
        >
        <FormField label="显示名" required
          ><TextInput
            bind:value={profileDisplayName}
            required
            maxlength={120}
            placeholder="请输入显示名"
            ariaLabel="显示名"
          /></FormField
        >
        <FormField label="邮箱"
          ><TextInput
            type="email"
            bind:value={profileEmail}
            placeholder="例如：name@example.com"
            ariaLabel="邮箱"
          /></FormField
        >
        <FormField label="电话"
          ><TextInput
            type="tel"
            bind:value={profilePhone}
            placeholder="例如：13800138000"
            ariaLabel="电话"
          /></FormField
        >
      </div>
    </section>
  </form>

  <form class="profile-section" on:submit|preventDefault={changePassword}>
    <h3>修改密码</h3>
    <div class="profile-password-row">
      <FormField label="当前密码" required
        ><PasswordInput
          bind:value={profileCurrentPassword}
          required
          autocomplete="current-password"
          placeholder="当前密码"
          ariaLabel="当前密码"
        /></FormField
      >
      <FormField label="新密码" required
        ><PasswordInput
          bind:value={profileNewPassword}
          required
          minlength={8}
          autocomplete="new-password"
          placeholder="新密码"
          ariaLabel="新密码"
        /></FormField
      >
      <FormField label="确认新密码" required
        ><PasswordInput
          bind:value={profileConfirmPassword}
          required
          minlength={8}
          autocomplete="new-password"
          placeholder="确认新密码"
          ariaLabel="确认新密码"
        /></FormField
      >
      <button class="primary" disabled={busy} aria-busy={busy}
        >{busy ? '正在更新' : '更新密码'}</button
      >
    </div>
  </form>

  <section class="profile-section">
    <h3>界面偏好</h3>
    <div class="profile-preferences">
      <FormField label="系统主题"
        ><div class="segmented-control" role="radiogroup" aria-label="系统主题">
          <button
            type="button"
            class:active={preferences.theme === 'auto'}
            role="radio"
            aria-checked={preferences.theme === 'auto'}
            on:click={() => selectTheme('auto')}
            ><Monitor
              size={16}
              strokeWidth={1.8}
              aria-hidden="true"
            />自动</button
          >
          <button
            type="button"
            class:active={preferences.theme === 'light'}
            role="radio"
            aria-checked={preferences.theme === 'light'}
            on:click={() => selectTheme('light')}
            ><Sun size={16} strokeWidth={1.8} aria-hidden="true" />浅色</button
          >
          <button
            type="button"
            class:active={preferences.theme === 'dark'}
            role="radio"
            aria-checked={preferences.theme === 'dark'}
            on:click={() => selectTheme('dark')}
            ><Moon size={16} strokeWidth={1.8} aria-hidden="true" />深色</button
          >
        </div></FormField
      >
      <FormField label="侧边导航栏"
        ><div
          class="segmented-control"
          role="radiogroup"
          aria-label="侧边导航栏模式"
        >
          <button
            type="button"
            class:active={preferences.sidebar_mode === 'fixed'}
            role="radio"
            aria-checked={preferences.sidebar_mode === 'fixed'}
            on:click={() =>
              (preferences = { ...preferences, sidebar_mode: 'fixed' })}
            >固定模式</button
          >
          <button
            type="button"
            class:active={preferences.sidebar_mode === 'hover'}
            role="radio"
            aria-checked={preferences.sidebar_mode === 'hover'}
            on:click={() =>
              (preferences = {
                ...preferences,
                sidebar_mode: 'hover',
                sidebar_collapsed: true
              })}>窄栏悬浮</button
          >
        </div></FormField
      >
      <FormField label="每页显示条目数">
        <DropdownSelect
          bind:value={pageSizeSelection}
          options={[
            { value: '10', label: '10 条' },
            { value: '20', label: '20 条' },
            { value: '50', label: '50 条' },
            { value: '100', label: '100 条' }
          ]}
          ariaLabel="每页显示条目数"
        />
      </FormField>
      <FormField label="触底自动加载">
        <div class="profile-preference-switch">
          <Switch
            checked={autoLoadMoreSelection}
            ariaLabel="触底自动加载"
            on:change={(event) => (autoLoadMoreSelection = event.detail)}
          />
        </div>
      </FormField>
    </div>
  </section>

  <section class="profile-section">
    <h3>组织关系</h3>
    {#if organizationRoles.length}
      <div class="profile-roles">
        {#each organizationRoles as role}
          <div class="profile-role">
            <span class={`scope-chip ${role.scope_type}`}
              >{scopeTypeLabel(role.scope_type)}</span
            ><span>{role.scope_name}</span><strong>{role.role_name}</strong>
          </div>
        {/each}
      </div>
    {:else}
      <p class="profile-empty">当前账号未配置组织角色。</p>
    {/if}
  </section>
</ModalDialog>

<style>
  .profile-preference-switch {
    display: flex;
    align-items: center;
    gap: 10px;
    min-height: 38px;
    color: var(--theme-fg-muted);
    font-size: 12px;
  }
</style>
