<script lang="ts">
  // Sections of a dialog (WAI-ARIA tabs): a list on the left, a scrolling row on narrow windows. Arrow keys, Home and
  // End move and select; Tab goes into the section.
  import type { Snippet } from "svelte";

  interface Props {
    label: string;
    tabs: { id: string; label: string }[];
    current: string;
    onselect: (id: string) => void;
    children: Snippet;
  }
  let { label, tabs, current, onselect, children }: Props = $props();
  let root: HTMLElement | undefined = $state();

  function keydown(e: KeyboardEvent) {
    const i = tabs.findIndex((t) => t.id === current);
    const to =
      e.key === "ArrowDown" || e.key === "ArrowRight" ? i + 1
      : e.key === "ArrowUp" || e.key === "ArrowLeft" ? i - 1
      : e.key === "Home" ? 0
      : e.key === "End" ? tabs.length - 1
      : null;
    if (to === null) return;
    e.preventDefault();
    const next = tabs[(to + tabs.length) % tabs.length];
    onselect(next.id);
    root?.querySelector<HTMLElement>(`#tab-${next.id}`)?.focus();
  }
</script>

<div class="tabs" bind:this={root}>
  <div class="tab-list" role="tablist" aria-label={label} tabindex="-1" onkeydown={keydown}>
    {#each tabs as t (t.id)}
      <!-- svelte-ignore a11y_autofocus -->
      <button
        type="button"
        role="tab"
        id="tab-{t.id}"
        aria-selected={t.id === current}
        aria-controls="panel-{t.id}"
        tabindex={t.id === current ? 0 : -1}
        autofocus={t.id === current}
        onclick={() => onselect(t.id)}>{t.label}</button>
    {/each}
  </div>
  {#key current}
    <div class="tab-panel" role="tabpanel" id="panel-{current}" aria-labelledby="tab-{current}">{@render children()}</div>
  {/key}
</div>
