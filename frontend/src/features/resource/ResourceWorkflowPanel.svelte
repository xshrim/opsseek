<script lang="ts">
  import {
    resourceAddStepTitle,
    resourceAddStepDescription
  } from './resourceWorkflow';
  export let step = 1;
  export let kind = '';
  export let subtype = '';
  export let basicConfigurationComplete = false;
  export let configurationComplete = false;
  export let hasReviewStep = false;
  export let onSelectStep: (step: number) => void = () => {};
  $: connectionLabel = hasReviewStep
    ? resourceAddStepTitle(2, kind, subtype)
    : '配置资源';
  $: stepTitle =
    step === 2 ? connectionLabel : resourceAddStepTitle(step, kind, subtype);
  $: stepDescription = resourceAddStepDescription(step, kind, subtype);
</script>

<section class="resource-add-workflow">
  <aside class="resource-add-steps" aria-label="新增资源步骤">
    <button
      class:active={step === 1}
      class:done={step > 1}
      type="button"
      on:click={() => onSelectStep(1)}><b>1</b><span>基础配置</span></button
    >
    <button
      class:active={step === 2}
      class:done={hasReviewStep && step > 2}
      disabled={!basicConfigurationComplete}
      type="button"
      on:click={() => basicConfigurationComplete && onSelectStep(2)}
      ><b>2</b><span>{connectionLabel}</span></button
    >
    {#if hasReviewStep}
      <button
        class:active={step === 3}
        disabled={!configurationComplete}
        type="button"
        on:click={() => configurationComplete && onSelectStep(3)}
        ><b>3</b><span>总结核验</span></button
      >
    {/if}
  </aside>

  <div class="resource-add-content" class:type-selection-content={step === 1}>
    <div class="resource-add-step-heading">
      <div class="resource-add-step-heading-copy">
        <h3>{stepTitle}</h3>
        {#if stepDescription}<small>{stepDescription}</small>{/if}
      </div>
    </div>
    <slot />
  </div>
</section>
