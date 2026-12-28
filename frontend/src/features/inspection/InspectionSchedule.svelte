<script lang="ts">
  import { onDestroy } from 'svelte';
  import { Clock3 } from 'lucide-svelte';
  import { api, ApiError } from '../../lib/api';
  import ModalDialog from '../../components/ModalDialog.svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import FormField from '../../components/FormField.svelte';
  import {
    periods,
    type Period,
    weekdays,
    week,
    dayNames,
    minuteSteps,
    hourSteps,
    twoDigits,
    planCron,
    readPlan
  } from './inspectionSchedule';

  export let value: string;
  export let onApply: (cron: string) => void;
  export let onCancel: () => void;

  const hours = Array.from({ length: 24 }, (_, i) => String(i));
  const minutes = Array.from({ length: 60 }, (_, i) => String(i));
  const dates = Array.from({ length: 31 }, (_, i) => String(i + 1));
  const options = (values: string[], unit: string) =>
    values.map((value) => ({ value, label: twoDigits(value) + ' ' + unit }));
  let plan = readPlan(value || '0 * * * *');
  let custom = plan.period === '自定义' ? value : undefined;
  let times: string[] = [];
  let pending = false;
  let error = '';
  let unavailable = false;
  let cancelPreview: (() => void) | undefined;
  $: cron = planCron(plan, custom ?? '');
  $: preview(cron);
  onDestroy(() => cancelPreview?.());

  function selectPeriod(period: Period) {
    if (period === '自定义' && custom === undefined) custom = cron;
    plan.period = period;
  }

  function preview(expression: string) {
    cancelPreview?.();
    times = [];
    error = '';
    unavailable = false;
    pending = Boolean(expression);
    if (!expression) return;
    const controller = new AbortController();
    const { signal } = controller;
    const timer = setTimeout(async () => {
      try {
        const result = await api.previewInspectionSchedule(
          expression,
          AbortSignal.any([signal, AbortSignal.timeout(5000)])
        );
        if (!signal.aborted) times = result.times;
      } catch (cause) {
        if (signal.aborted) return;
        if (cause instanceof ApiError && cause.status === 400)
          error = cause.message;
        else unavailable = true;
      } finally {
        if (!signal.aborted) pending = false;
      }
    }, 200);
    cancelPreview = () => {
      clearTimeout(timer);
      controller.abort();
    };
  }
</script>

<ModalDialog
  title="定时计划"
  size="small"
  confirmLabel="应用"
  closeOnBackdrop
  {onCancel}
  confirmDisabled={!cron || pending || Boolean(error)}
  onConfirm={() => onApply(cron)}
>
  <div class="schedule">
    <div class="periods" role="group" aria-label="执行周期">
      {#each periods as period}
        <button
          type="button"
          aria-pressed={period === plan.period}
          on:click={() => selectPeriod(period)}>{period}</button
        >
      {/each}
    </div>
    {#if plan.period === '自定义'}
      <FormField label="Cron 表达式" {error}>
        <TextInput
          ariaLabel="Cron 表达式"
          value={custom ?? ''}
          maxlength={200}
          placeholder="30 9 * * 1-5"
          on:value={({ detail }) => (custom = String(detail))}
        />
      </FormField>
      <small>分 0–59　时 0–23　日 1–31　月 1–12　周 0–6（周日为 0）</small>
    {:else}
      {#if plan.period === '每周'}
        <div class="weekday-heading">
          <span>执行日</span>
          <button type="button" on:click={() => (plan.days = [...weekdays])}
            >周一至周五</button
          >
          <button type="button" on:click={() => (plan.days = ['6', '0'])}
            >周末</button
          >
        </div>
        <div class="week" role="group" aria-label="执行日">
          {#each week as day}
            <button
              type="button"
              aria-pressed={plan.days.includes(day)}
              on:click={() =>
                (plan.days = plan.days.includes(day)
                  ? plan.days.filter((item) => item !== day)
                  : [...plan.days, day])}>{dayNames[Number(day)]}</button
            >
          {/each}
        </div>
      {/if}
      <div class="fields">
        {#if plan.period === '按分钟'}
          <FormField label="执行间隔" asLabel={false}>
            <DropdownSelect
              ariaLabel="分钟间隔"
              options={minuteSteps.map((value) => ({
                value,
                label: value === '1' ? '每分钟' : '每 ' + value + ' 分钟'
              }))}
              bind:value={plan.minuteStep}
            />
          </FormField>
        {:else}
          {#if plan.period === '按小时'}
            <FormField label="执行间隔" asLabel={false}>
              <DropdownSelect
                ariaLabel="小时间隔"
                options={hourSteps.map((value) => ({
                  value,
                  label: value === '1' ? '每小时' : '每 ' + value + ' 小时'
                }))}
                bind:value={plan.hourStep}
              />
            </FormField>
          {:else}
            {#if plan.period === '每月'}
              <FormField label="执行日" asLabel={false}>
                <DropdownSelect
                  ariaLabel="每月日期"
                  options={options(dates, '日')}
                  bind:value={plan.date}
                />
              </FormField>
            {/if}
            <FormField label="小时" asLabel={false}>
              <DropdownSelect
                ariaLabel="小时"
                options={options(hours, '时')}
                bind:value={plan.hour}
              />
            </FormField>
          {/if}
          <FormField label="分钟" asLabel={false}>
            <DropdownSelect
              ariaLabel="分钟"
              options={options(minutes, '分')}
              bind:value={plan.minute}
            />
          </FormField>
        {/if}
      </div>
      {#if plan.period === '每月' && Number(plan.date) > 28}
        <small>没有 {plan.date} 日的月份会跳过。</small>
      {/if}
      <div class="expression">
        Cron <code>{cron || '请选择至少一个执行日'}</code>
      </div>
    {/if}
    <div class="preview" aria-live="polite">
      <div class="heading">
        <Clock3 size={14} /> 接下来三次计划时间 <small>运行环境时区</small>
      </div>
      {#if pending}
        <small>正在计算…</small>
      {:else if unavailable}
        <small>预览暂不可用，保存任务时会重新校验。</small>
      {:else if error && plan.period !== '自定义'}
        <span role="alert">{error}</span>
      {:else}
        {#each times as time}
          <time datetime={time}
            >{time.slice(0, 10)}　{time.slice(
              11,
              cron.startsWith('@every ') ? 19 : 16
            )}
            <small>UTC{time.endsWith('Z') ? '' : time.slice(-6)}</small></time
          >
        {/each}
      {/if}
    </div>
  </div>
</ModalDialog>

<style>
  .schedule {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 14px;
    font-size: 12px;
    color: var(--theme-fg);
  }
  .periods,
  .week,
  .fields {
    display: grid;
    grid-auto-columns: minmax(0, 1fr);
    grid-auto-flow: column;
    gap: 4px;
  }
  .periods {
    background: var(--theme-bg-subtle);
    padding: 3px;
    border-radius: 5px;
  }
  .fields {
    gap: 10px;
  }
  button {
    background: transparent;
    color: var(--theme-fg-muted);
    border: 0;
    font-size: 12px;
    padding: 0;
    border-radius: 4px;
    min-height: 30px;
    white-space: nowrap;
  }
  button:hover,
  .weekday-heading button {
    color: var(--theme-action);
  }
  button[aria-pressed='true'] {
    color: var(--theme-fg-strong);
    background: var(--theme-bg-selected);
    font-weight: 600;
    box-shadow: inset 0 0 0 1px var(--theme-action);
  }
  .week button[aria-pressed='false'] {
    background: var(--theme-bg-subtle);
  }
  .weekday-heading,
  .heading,
  .expression,
  time {
    display: flex;
    gap: 8px;
    align-items: center;
  }
  .weekday-heading {
    margin-bottom: -8px;
  }
  .heading small,
  time small {
    margin-left: auto;
  }
  .weekday-heading span {
    margin-right: auto;
  }
  .weekday-heading button {
    min-height: 22px;
    font-size: 11px;
  }
  .expression {
    color: var(--theme-fg-muted);
  }
  code {
    color: var(--theme-fg-strong);
    font-size: 13px;
  }
  small {
    font-size: 11px;
    color: var(--theme-fg-muted);
  }
  .preview {
    display: grid;
    align-content: start;
    gap: 7px;
    min-height: 110px;
    border-top: 1px solid var(--theme-divider);
    padding-top: 12px;
    font-variant-numeric: tabular-nums;
  }
  .heading {
    margin-bottom: 4px;
    color: var(--theme-fg-strong);
  }
  [role='alert'] {
    color: var(--theme-danger);
  }
  @media (max-width: 450px) {
    .periods {
      grid-auto-flow: row;
      grid-template-columns: repeat(3, 1fr);
    }
    .fields {
      gap: 4px;
    }
    .week button {
      font-size: 11px;
    }
  }
</style>
