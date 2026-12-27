<script lang="ts">
  import { onMount } from 'svelte';

  export let className = '';
  export let dialogClass = '';
  export let labelledBy = '';
  export let label = '';
  export let closeOnBackdrop = true;
  export let modal = true;
  export let inertTarget = '';
  export let maskTarget = '';
  export let positionTarget = '';
  export let stretchTarget = false;
  export let widthTargetRatio = 0;
  export let alignTargetTop = false;
  export let resizable = true;
  export let overflowMode: 'clip' | 'scroll' | 'expand' = 'scroll';
  export let autoHeight = false;
  export let fullscreen = false;
  export let initialTopRatio = 0.15;
  export let onBackdrop: () => void = () => {};

  let dialogElement: HTMLDialogElement;
  let mounted = false;
  let targetMaskStyle = '';
  type Geometry = { left: number; top: number; width: number; height?: number };
  let manual: Geometry | null = null;
  let interaction: {
    edge: 'left' | 'right' | 'move';
    pointerId: number;
    x: number;
    y: number;
    rect: DOMRect;
  } | null = null;

  const viewportMargin = 20;
  const minWidth = 320;
  const minHeight = 220;

  function updateTargetMask() {
    const target = maskTarget
      ? document.querySelector<HTMLElement>(maskTarget)
      : null;
    if (!target) {
      targetMaskStyle = '';
      return;
    }
    const rect = target.getBoundingClientRect();
    targetMaskStyle = `left:${rect.left}px;top:${rect.top}px;width:${rect.width}px;height:${rect.height}px`;
  }

  function clamp(value: number, min: number, max: number) {
    return Math.min(Math.max(value, min), Math.max(min, max));
  }

  function applyGeometry({ left, top, width, height }: Geometry) {
    const style = dialogElement.style;
    const availableWidth = window.innerWidth - 2 * viewportMargin;
    const availableHeight = window.innerHeight - 2 * viewportMargin;
    width = Math.min(width, availableWidth);
    const measuredHeight = Math.min(
      height ?? dialogElement.getBoundingClientRect().height,
      availableHeight
    );
    left = clamp(
      left,
      viewportMargin,
      window.innerWidth - width - viewportMargin
    );
    top = clamp(
      top,
      viewportMargin,
      window.innerHeight - measuredHeight - viewportMargin
    );
    style.margin = '0';
    style.inset = `${top}px auto auto ${left}px`;
    style.transform = 'none';
    style.width = `${width}px`;
    style.maxHeight = `${window.innerHeight - top - viewportMargin}px`;
    style.height = height === undefined ? 'auto' : `${measuredHeight}px`;
  }

  function capturePointer(pointerId: number) {
    try {
      dialogElement.setPointerCapture?.(pointerId);
    } catch {
      // Window-level listeners below still track the interaction when the
      // browser rejects capture for a native dialog in the top layer.
    }
  }

  function releasePointer(pointerId: number) {
    try {
      dialogElement.releasePointerCapture?.(pointerId);
    } catch {
      // The pointer may already have been released by the browser.
    }
  }

  function positionDialog(isFullscreen: boolean) {
    updateTargetMask();
    const style = dialogElement.style;
    if (isFullscreen) {
      style.cssText =
        'inset:12px; margin:0; width:calc(100vw - 24px); height:calc(100dvh - 24px); max-width:none; max-height:none; transform:none';
      return;
    }
    if (manual) {
      style.maxWidth = '';
      applyGeometry(manual);
      return;
    }
    const target = positionTarget
      ? document
          .querySelector<HTMLElement>(positionTarget)
          ?.getBoundingClientRect()
      : null;
    if (target && stretchTarget) {
      applyGeometry(target);
      return;
    }
    const fitContent = overflowMode === 'expand' || autoHeight;
    if (!target && !fitContent) {
      style.cssText = '';
      return;
    }
    const top =
      target && alignTargetTop
        ? target.top
        : window.innerHeight * initialTopRatio;
    // Keep the scroll limit in place while measuring a content-sized dialog.
    if (fitContent) {
      style.height = 'auto';
      style.maxHeight = `${window.innerHeight - top - viewportMargin}px`;
    }
    style.width =
      target && widthTargetRatio > 0
        ? `${Math.max(minWidth, target.width * widthTargetRatio)}px`
        : '';
    const rect = dialogElement.getBoundingClientRect();
    applyGeometry({
      left: target
        ? target.left + (target.width - rect.width) / 2
        : (window.innerWidth - rect.width) / 2,
      top,
      width: rect.width,
      height: fitContent ? undefined : rect.height
    });
  }

  function handlePointerDown(event: PointerEvent) {
    if (fullscreen || interaction || event.button !== 0 || !event.isPrimary)
      return;
    const target = event.target;
    if (
      !(target instanceof Element) ||
      target.closest('dialog') !== dialogElement
    )
      return;
    const edge = target.closest<HTMLElement>('[data-dialog-resize]')?.dataset
      .dialogResize;
    if (
      !edge &&
      (!target.closest('.modal-dialog-header, [data-dialog-drag-handle]') ||
        target.closest(
          'button, a, input, select, textarea, .message-banner, [data-dialog-no-drag]'
        ))
    )
      return;
    interaction = {
      edge: edge === 'left' || edge === 'right' ? edge : 'move',
      pointerId: event.pointerId,
      x: event.clientX,
      y: event.clientY,
      rect: dialogElement.getBoundingClientRect()
    };
    capturePointer(event.pointerId);
    event.preventDefault();
  }

  function handlePointerMove(event: PointerEvent) {
    if (!interaction || interaction.pointerId !== event.pointerId) return;
    const { edge, rect, x, y } = interaction;
    const dx = event.clientX - x;
    const dy = event.clientY - y;
    if (edge === 'move') {
      const fitsContent =
        (autoHeight || overflowMode === 'expand') &&
        !stretchTarget &&
        manual?.height === undefined;
      manual = {
        left: rect.left + dx,
        top: rect.top + dy,
        width: rect.width,
        height: fitsContent ? undefined : rect.height
      };
    } else {
      const fromLeft = edge === 'left';
      const width = clamp(
        rect.width + (fromLeft ? -dx : dx),
        Math.min(rect.width, minWidth),
        (fromLeft ? rect.right : window.innerWidth - rect.left) - viewportMargin
      );
      const height = clamp(
        rect.height + dy,
        Math.min(rect.height, minHeight),
        window.innerHeight - rect.top - viewportMargin
      );
      manual = {
        left: fromLeft ? rect.right - width : rect.left,
        top: rect.top,
        width,
        height
      };
    }
    applyGeometry(manual);
  }

  function handlePointerUp(event: PointerEvent) {
    if (interaction?.pointerId === event.pointerId) {
      releasePointer(event.pointerId);
      interaction = null;
    }
  }

  function handleCancel(event: Event) {
    event.preventDefault();
    if (closeOnBackdrop) onBackdrop();
  }

  function handleBackdrop(event: MouseEvent) {
    if (!closeOnBackdrop || event.currentTarget !== event.target) return;
    if (event.currentTarget === dialogElement) {
      const rect = dialogElement.getBoundingClientRect();
      if (
        event.clientX >= rect.left &&
        event.clientX <= rect.right &&
        event.clientY >= rect.top &&
        event.clientY <= rect.bottom
      )
        return;
    }
    onBackdrop();
  }

  onMount(() => {
    if (modal) dialogElement.showModal();
    else dialogElement.show();

    const inertElements = inertTarget
      ? Array.from(document.querySelectorAll<HTMLElement>(inertTarget))
      : [];
    const previousInert = inertElements.map((element) => element.inert);
    inertElements.forEach((element) => {
      element.inert = true;
    });

    mounted = true;
    const handleWindowResize = () => positionDialog(fullscreen);
    window.addEventListener('resize', handleWindowResize);
    window.addEventListener('scroll', updateTargetMask, true);
    // Pointer capture normally retargets moves to the dialog. Window capture
    // keeps dragging and resizing working when the native dialog is promoted
    // to the browser top layer.
    window.addEventListener('pointermove', handlePointerMove, true);
    window.addEventListener('pointerup', handlePointerUp, true);
    window.addEventListener('pointercancel', handlePointerUp, true);
    return () => {
      window.removeEventListener('resize', handleWindowResize);
      window.removeEventListener('scroll', updateTargetMask, true);
      window.removeEventListener('pointermove', handlePointerMove, true);
      window.removeEventListener('pointerup', handlePointerUp, true);
      window.removeEventListener('pointercancel', handlePointerUp, true);
      inertElements.forEach((element, index) => {
        element.inert = previousInert[index];
      });
      if (dialogElement.open) dialogElement.close();
    };
  });

  // Style writes on the bound element must never schedule a fresh initial layout.
  $: if (mounted) positionDialog(fullscreen);
</script>

<div
  class={`dialog-backdrop ${className}`.trim()}
  role="presentation"
  on:click={handleBackdrop}
>
  {#if maskTarget && targetMaskStyle}
    <div
      class="dialog-target-mask"
      style={targetMaskStyle}
      aria-hidden="true"
      on:click={handleBackdrop}
    ></div>
  {/if}
  <dialog
    bind:this={dialogElement}
    aria-modal={modal ? 'true' : undefined}
    class={`dialog ${dialogClass} dialog-overflow-${overflowMode}`.trim()}
    aria-labelledby={labelledBy || undefined}
    aria-label={label || undefined}
    on:click={handleBackdrop}
    on:cancel={handleCancel}
    on:pointerdown={handlePointerDown}
  >
    <slot />
    {#if resizable && !fullscreen}
      <button
        class="dialog-resize-handle dialog-resize-handle-left"
        type="button"
        aria-label="调整弹窗大小"
        data-dialog-resize="left"
      ></button>
      <button
        class="dialog-resize-handle dialog-resize-handle-right"
        type="button"
        aria-label="调整弹窗大小"
        data-dialog-resize="right"
      ></button>
    {/if}
  </dialog>
</div>

<style>
  .dialog-resize-handle {
    position: absolute;
    bottom: 0;
    z-index: 3;
    width: 22px;
    height: 22px;
    padding: 0;
    background: transparent;
    border: 0;
    cursor: nwse-resize;
    touch-action: none;
    user-select: none;
  }
  .dialog-resize-handle-left {
    left: 0;
    cursor: nesw-resize;
  }
  .dialog-resize-handle-right {
    right: 0;
  }
  .dialog-resize-handle::after {
    position: absolute;
    right: 4px;
    bottom: 4px;
    width: 9px;
    height: 9px;
    border-right: 1px solid var(--theme-fg-subtle);
    border-bottom: 1px solid var(--theme-fg-subtle);
    content: '';
    opacity: 0.65;
  }
  .dialog-resize-handle-left::after {
    right: auto;
    left: 4px;
    transform: scaleX(-1);
  }
  :global([data-dialog-drag-handle]) {
    cursor: move;
    touch-action: none;
    user-select: none;
  }
  .dialog-target-mask {
    position: fixed;
    z-index: 0;
    background: var(--theme-overlay-subtle);
    pointer-events: auto;
  }
</style>
