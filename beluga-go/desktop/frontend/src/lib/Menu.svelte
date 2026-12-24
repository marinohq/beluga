<script lang="ts">
  // A small drop-down menu on an icon button: arrow keys move, Escape or a click elsewhere closes it and focus goes
  // back to the button.
  import { tick } from "svelte";
  import Icon from "./Icon.svelte";

  interface Item {
    label: string;
    danger?: boolean;
    run: () => void;
  }
  let { label, items }: { label: string; items: Item[] } = $props();
  const layer = "showPopover" in HTMLElement.prototype ? "manual" : undefined; // older webviews: a plain fixed box
  let open = $state(false);
  let root: HTMLElement | undefined = $state();
  let button: HTMLButtonElement | undefined = $state();

  let sheet: HTMLElement | undefined = $state();

  const entries = () => [...(root?.querySelectorAll<HTMLButtonElement>('[role="menuitem"]') ?? [])];

  async function show() {
    open = !open;
    if (!open) return;
    await tick();
    // The browser's top layer: no scrolling box around the button can cut the menu off.
    if (layer) sheet?.showPopover();
    place();
    entries()[0]?.focus({ preventScroll: true });
  }
  /** Under the button, or above it when there is no room, and always inside the window. */
  function place() {
    if (!open || !sheet || !button) return;
    const b = button.getBoundingClientRect();
    const [w, h, gap] = [sheet.offsetWidth, sheet.offsetHeight, 5];
    const below = b.bottom + gap + h <= innerHeight - gap;
    const up = !below && b.top - gap - h >= gap;
    const top = below ? b.bottom + gap : up ? b.top - gap - h : Math.max(gap, innerHeight - gap - h);
    const left = Math.min(Math.max(gap, b.right - w), Math.max(gap, innerWidth - gap - w));
    sheet.style.top = `${top}px`;
    sheet.style.left = `${left}px`;
    sheet.style.transformOrigin = `${Math.round(b.right - left - b.width / 2)}px ${up ? "100%" : "0"}`;
  }
  function close() {
    open = false;
    button?.focus();
  }
  function keydown(e: KeyboardEvent) {
    if (!open) return;
    const list = entries();
    const i = list.indexOf(document.activeElement as HTMLButtonElement);
    const go = (n: number) => list[(n + list.length) % list.length]?.focus();
    if (e.key === "Escape") close();
    else if (e.key === "ArrowDown") go(i + 1);
    else if (e.key === "ArrowUp") go(i - 1);
    else if (e.key === "Home") go(0);
    else if (e.key === "End") go(-1);
    else if (e.key === "Tab") open = false;
    else return;
    if (e.key !== "Tab") e.preventDefault();
  }
</script>

<svelte:window onresize={place} onscrollcapture={place} onpointerdown={(e) => open && !root?.contains(e.target as Node) && (open = false)} />

<!-- svelte-ignore a11y_no_static_element_interactions -->
<span class="menu-root" bind:this={root} onkeydown={keydown}>
  <button type="button" class="icon-btn" bind:this={button} aria-label={label} title={label} aria-haspopup="menu" aria-expanded={open} onclick={show}>
    <Icon name="more" size="1.2rem" />
  </button>
  {#if open}
    <span class="menu" role="menu" aria-label={label} popover={layer} bind:this={sheet}>
      {#each items as it (it.label)}
        <button
          type="button"
          role="menuitem"
          tabindex="-1"
          class:danger-item={it.danger}
          onclick={() => {
            close();
            it.run();
          }}>{it.label}</button>
      {/each}
    </span>
  {/if}
</span>
