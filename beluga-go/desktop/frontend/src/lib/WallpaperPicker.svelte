<script lang="ts">
  import type { Theme } from "./themes";
  import { tile, wallpapers } from "./wallpaper";

  let { current, theme, onpick }: { current: string; theme: Theme; onpick: (id: string) => void } = $props();
  const choices = $derived([{ id: "none", label: "None" }, ...wallpapers].map((w) => ({ id: w.id, label: w.label, url: tile(w.id, theme) })));
</script>

<div class="theme-grid wall-grid" role="radiogroup" aria-label="Chat wallpaper">
  {#each choices as w (w.id)}
    <label class="theme-card">
      <input type="radio" class="sr" name="wallpaper" value={w.id} checked={w.id === current} onchange={() => onpick(w.id)} />
      <span class="theme-mini wall-mini" aria-hidden="true" style:background-image={w.url ? `url("${w.url}")` : "none"}></span>
      <span class="theme-name">{w.label}</span>
    </label>
  {/each}
</div>
