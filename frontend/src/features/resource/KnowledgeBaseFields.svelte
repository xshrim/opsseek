<script lang="ts">
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import FormField from '../../components/FormField.svelte';
  import PasswordInput from '../../components/PasswordInput.svelte';
  import Switch from '../../components/Switch.svelte';
  import TextArea from '../../components/TextArea.svelte';
  import TextInput from '../../components/TextInput.svelte';

  export let values: Record<string, string>;
  export let apiKey = '';
  export let credentialConfigured: boolean;
  export let isAgent: boolean;
  export let attempted: boolean;
  export let methods: string[];

  const methodNames: Record<string, string> = {
    hybrid_search: '混合检索',
    semantic_search: '语义检索',
    keyword_search: '关键词检索',
    full_text_search: '全文检索'
  };
  $: needsKey = !isAgent && !credentialConfigured;
</script>

<div class="knowledge-fields">
  {#if values.source_type === 'dify'}
    <div class="dataset">
      <FormField
        label="Dify API 根地址"
        required
        invalid={attempted && !values.base_url?.trim()}
      >
        <TextInput
          type="url"
          bind:value={values.base_url}
          required
          placeholder="https://api.dify.ai/v1"
        />
      </FormField>
      <FormField
        label="Dify Dataset ID"
        required
        invalid={attempted && !values.dataset_id?.trim()}
      >
        <TextInput
          bind:value={values.dataset_id}
          required
          placeholder="数据集 ID"
        />
      </FormField>
      <FormField
        label="Dify Dataset API Key"
        required={!isAgent}
        invalid={attempted && needsKey && !apiKey.trim()}
      >
        <PasswordInput
          bind:value={apiKey}
          required={needsKey}
          placeholder={credentialConfigured
            ? '留空保留已保存的密钥'
            : isAgent
              ? '可选'
              : '数据集 API Key'}
          ariaLabel="Dify Dataset API Key"
          secretLabel="Dify Dataset API Key"
          autocomplete="new-password"
        />
      </FormField>
    </div>
    <div class="retrieval">
      <FormField label="检索方式" asLabel={false}>
        <DropdownSelect
          floating
          value={values.search_method || 'hybrid_search'}
          ariaLabel="检索方式"
          options={methods.map((value) => ({
            value,
            label: methodNames[value] ?? value
          }))}
          on:change={(e) => (values.search_method = String(e.detail))}
        />
      </FormField>
      <FormField label="相关度阈值">
        <TextInput
          type="number"
          min="0"
          max="1"
          step="any"
          value={values.score_threshold ?? '0.5'}
          on:value={(e) => (values.score_threshold = String(e.detail))}
        />
      </FormField>
      <FormField label="启用相关度阈值" asLabel={false}>
        <div class="resource-switch-field">
          <Switch
            ariaLabel="启用相关度阈值"
            checked={values.score_threshold_enabled === 'true'}
            on:change={(e) => {
              values.score_threshold_enabled = String(e.detail);
              if (e.detail && !values.score_threshold)
                values.score_threshold = '0.5';
            }}
          />
        </div>
      </FormField>
      <FormField label="返回片段数">
        <TextInput
          type="number"
          min="1"
          max="20"
          step={1}
          value={values.top_k ?? '5'}
          on:value={(e) => (values.top_k = String(e.detail))}
        />
      </FormField>
    </div>
  {:else}
    <div class="embedding">
      <FormField
        label="向量模型"
        required
        invalid={attempted && !values.embedding_model?.trim()}
      >
        <TextInput
          bind:value={values.embedding_model}
          required
          placeholder="支持 1536 维输出的向量模型"
        />
      </FormField>
      <FormField
        label="向量模型 Provider ID"
        required
        invalid={attempted && !values.embedding_provider_id?.trim()}
      >
        <TextInput
          bind:value={values.embedding_provider_id}
          required
          placeholder="向量模型所在渠道的 ID"
        />
      </FormField>
    </div>
    <FormField
      label="托管文档"
      required
      invalid={attempted && !values.documents?.trim()}
    >
      <TextArea
        bind:value={values.documents}
        rows={5}
        required
        placeholder={'[{"id":"runbook","title":"操作手册","content":"文档正文"}]'}
      />
    </FormField>
  {/if}
</div>

<style>
  .knowledge-fields {
    display: grid;
    container-type: inline-size;
    gap: 14px;
    min-width: 0;
  }
  .dataset,
  .retrieval,
  .embedding {
    display: grid;
    gap: 14px;
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .dataset {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
  .retrieval {
    grid-template-columns: repeat(4, minmax(0, 1fr));
  }
  @container (max-width: 560px) {
    .dataset,
    .embedding {
      grid-template-columns: minmax(0, 1fr);
    }
    .retrieval {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
</style>
