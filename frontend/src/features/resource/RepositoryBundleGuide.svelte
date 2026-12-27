<script lang="ts">
  import { Check, Copy, X } from 'lucide-svelte';
  import Dialog from '../../components/Dialog.svelte';
  import type { Resource } from '../../lib/api';

  export let resource: Resource | null = null;
  let open = false;
  let copied = '';
  $: resourceID = resource?.id ?? '<资源 ID>';
  $: apiBase = 'https://opsseek.example.com';
  $: apiUpload = [
    'curl -fsS -b "$COOKIE_FILE" \\',
    "  -F 'bundle=@opsseek.bundle' \\",
    '  "' + apiBase + '/api/v1/resources/' + resourceID + '/bundle"'
  ].join('\n');

  async function copyCommand() {
    await navigator.clipboard.writeText(apiUpload);
    copied = 'api';
    window.setTimeout(() => (copied = ''), 1600);
  }
</script>

<button class="guide-link" type="button" on:click={() => (open = true)}
  >该如何做</button
>

{#if open}
  <Dialog
    className="repository-guide-backdrop"
    dialogClass="repository-guide-dialog"
    modal={false}
    label="如何生成并上传 Git Bundle"
    closeOnBackdrop
    onBackdrop={() => (open = false)}
  >
    <section class="guide-modal">
      <header data-dialog-drag-handle>
        <div>
          <h2>如何生成并上传 Git Bundle</h2>
          <p>初次上传需包含目标提交可达的历史；可按实际范围选择打包方式。</p>
        </div>
        <button
          class="close-button"
          type="button"
          aria-label="关闭"
          on:click={() => (open = false)}
          ><X size={17} aria-hidden="true" /></button
        >
      </header>
      <section class="guide-section" aria-labelledby="bundle-heading">
        <h3 id="bundle-heading">打包</h3>
        <p>初次上传需包含目标提交可达的历史；可按实际范围选择以下方式。</p>
        <ol>
          <li>
            <strong>打包全部本地引用</strong>
            <pre><code
                >git bundle create opsseek.bundle --all
git bundle verify opsseek.bundle</code
              ></pre>
          </li>
          <li>
            <strong>打包指定分支的全部提交</strong>
            <p>
              默认使用当前分支；将 <code>BRANCH</code> 改为分支名即可打包其他分支。
            </p>
            <pre><code
                >BRANCH="$(git branch --show-current)"
git bundle create opsseek.bundle "$BRANCH"
git bundle verify opsseek.bundle</code
              ></pre>
          </li>
          <li>
            <strong>打包指定分支的指定提交</strong>
            <p>在临时裸仓库中定位提交，不会修改当前工作副本中的分支。</p>
            <pre><code
                >(
  BRANCH=release; COMMIT=&lt;commit-id&gt;; TMP="$(mktemp -d)"
  trap 'rm -rf "$TMP"' EXIT
  git clone --quiet --bare . "$TMP/repository.git" &amp;&amp;
    git -C "$TMP/repository.git" update-ref "refs/heads/$BRANCH" "$COMMIT" &amp;&amp;
    git -C "$TMP/repository.git" bundle create "$PWD/opsseek.bundle" "refs/heads/$BRANCH"
)
git bundle verify opsseek.bundle</code
              ></pre>
          </li>
          <li>
            <strong>从已上传的提交增量更新</strong>
            <p>仅当平台已保存基础提交时使用，首次上传不能使用此方式。</p>
            <pre><code
                >BASE_COMMIT=&lt;平台已保存的旧提交&gt;
BRANCH=main
git bundle create opsseek.bundle "$BASE_COMMIT..$BRANCH"
git bundle verify opsseek.bundle</code
              ></pre>
          </li>
        </ol>
        <div class="bundle-comparison" aria-label="Bundle 打包方式差异">
          <table>
            <thead>
              <tr
                ><th>方式</th><th>打包内容</th><th>未上传过</th><th>已上传过</th
                ></tr
              >
            </thead>
            <tbody>
              <tr>
                <th>全部本地引用</th>
                <td>全部分支、标签及其可达历史</td>
                <td>可用</td>
                <td>可用</td>
              </tr>
              <tr>
                <th>指定分支全部提交</th>
                <td>指定分支头及其可达的完整提交历史</td>
                <td>可用</td>
                <td>可用</td>
              </tr>
              <tr>
                <th>指定分支的指定提交</th>
                <td>指定提交及其可达历史，并保留指定分支引用</td>
                <td>可用</td>
                <td>可用</td>
              </tr>
              <tr>
                <th>增量更新</th>
                <td>基础提交之后的新增对象和目标分支引用</td>
                <td>不可用</td>
                <td>基础提交已存在时可用</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
      <section class="guide-section" aria-labelledby="upload-heading">
        <h3 id="upload-heading">上传</h3>
        <div class="upload-method">
          <h4>页面上传</h4>
          <p>适用于在平台中创建或编辑 Bundle 仓库资源。</p>
          <ol>
            <li>选择或拖入已生成并校验的 <code>.bundle</code> 文件。</li>
            <li>点击上传，依次等待页面显示上传进度、校验、合并和仓库预览。</li>
            <li>
              完成后确认目录预览、分支和
              commit；编辑已有资源时，不选新文件即可保留当前 Bundle。
            </li>
          </ol>
        </div>
        <div class="upload-method">
          <div class="api-heading">
            <h4>API 上传</h4>
            <button
              type="button"
              class="copy-button"
              aria-label="复制上传命令"
              data-tooltip="复制上传命令"
              on:click={() => void copyCommand()}
              >{#if copied === 'api'}<Check
                  size={15}
                  aria-hidden="true"
                />{:else}<Copy size={15} aria-hidden="true" />{/if}</button
            >
          </div>
          <p>
            用 multipart 请求向已创建的 Bundle 仓库资源上传文件。将地址、资源 ID
            和 Cookie 替换为实际值；账号需有该资源的更新权限。
          </p>
          <pre><code>{apiUpload}</code></pre>
          <p>
            API 返回成功后再视为上传完成；响应会包含合并后的默认分支、commit
            和仓库预览。若尚未创建资源，可先创建类型为
            <code>Repository / Bundle</code> 的资源，再使用此接口上传。
          </p>
        </div>
      </section>
    </section>
  </Dialog>
{/if}

<style>
  .guide-link {
    padding: 2px 0;
    border: 0;
    background: transparent;
    color: var(--theme-action);
    font-size: 11px;
    cursor: pointer;
    text-decoration: underline;
    text-underline-offset: 3px;
    white-space: nowrap;
  }
  :global(.dialog.repository-guide-dialog) {
    position: fixed;
    display: flex;
    flex-direction: column;
    width: min(900px, calc(100vw - 36px));
    max-height: min(calc(100dvh - 96px), 620px);
    padding: 0;
    overflow: hidden;
    border: 1px solid var(--theme-border);
    border-radius: 8px;
    background: var(--theme-bg-surface);
    color: var(--theme-fg);
    box-shadow: var(--theme-shadow);
  }
  .guide-modal {
    display: grid;
    overflow: auto;
    align-content: start;
    gap: 16px;
    padding: 18px;
  }
  .guide-modal header,
  .api-heading {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 12px;
  }
  .guide-modal h2 {
    margin: 0;
    color: var(--theme-fg-strong);
    font-size: 15px;
  }
  .guide-section {
    display: grid;
    gap: 10px;
  }
  .guide-section h3 {
    margin: 0;
    color: var(--theme-fg-strong);
    font-size: 13px;
  }
  .upload-method {
    display: grid;
    gap: 8px;
  }
  .upload-method h4 {
    margin: 0;
    color: var(--theme-fg-strong);
    font-size: 12px;
  }
  .guide-modal p {
    margin: 5px 0 0;
    color: var(--theme-fg-muted);
    font-size: 12px;
    line-height: 1.55;
  }
  .close-button,
  .copy-button {
    display: grid;
    width: 30px;
    height: 30px;
    flex: 0 0 auto;
    place-items: center;
    border: 1px solid var(--theme-border);
    border-radius: 5px;
    background: var(--theme-bg-raised);
    color: var(--theme-fg-muted);
    cursor: pointer;
  }
  .guide-section ol {
    display: grid;
    gap: 14px;
    margin: 0;
    padding-left: 22px;
  }
  .guide-section li::marker {
    color: var(--theme-action);
    font-weight: 700;
  }
  .guide-section li > strong {
    color: var(--theme-fg-strong);
    font-size: 12px;
  }
  .guide-modal pre {
    overflow-x: hidden;
    overflow-y: auto;
    margin: 8px 0 0;
    padding: 10px 12px;
    border: 1px solid var(--theme-border);
    border-radius: 5px;
    background: var(--theme-bg-subtle);
    color: var(--theme-fg-strong);
    font:
      11px/1.6 ui-monospace,
      SFMono-Regular,
      Menlo,
      monospace;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .bundle-comparison {
    width: 100%;
    max-width: 100%;
    border: 1px solid var(--theme-border);
    border-radius: 5px;
  }
  .bundle-comparison table {
    width: 100%;
    border-collapse: collapse;
    table-layout: fixed;
    color: var(--theme-fg);
    font-size: 10px;
    line-height: 1.5;
  }
  .bundle-comparison th,
  .bundle-comparison td {
    padding: 8px 10px;
    border-bottom: 1px solid var(--theme-border);
    text-align: left;
    vertical-align: top;
    overflow-wrap: anywhere;
    word-break: break-word;
  }
  .bundle-comparison th:nth-child(1),
  .bundle-comparison td:nth-child(1) {
    width: 24%;
  }
  .bundle-comparison th:nth-child(2),
  .bundle-comparison td:nth-child(2) {
    width: 42%;
  }
  .bundle-comparison th:nth-child(3),
  .bundle-comparison td:nth-child(3),
  .bundle-comparison th:nth-child(4),
  .bundle-comparison td:nth-child(4) {
    width: 17%;
  }
  .bundle-comparison thead th {
    background: var(--theme-bg-subtle);
    color: var(--theme-fg-strong);
    font-weight: 700;
  }
  .bundle-comparison tbody th {
    color: var(--theme-fg-strong);
    font-weight: 600;
  }
  .bundle-comparison tbody tr:last-child th,
  .bundle-comparison tbody tr:last-child td {
    border-bottom: 0;
  }
</style>
