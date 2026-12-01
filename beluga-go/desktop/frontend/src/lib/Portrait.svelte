<script lang="ts">
  // The contact's own Balu. Decoration: the words beside it say the name and whether they are online.
  import { portrait } from "./portrait";

  let { short, online }: { short: string; online: boolean } = $props();
  const p = $derived(portrait(short));
</script>

<span class="presence" class:away={!online} style:--tint={p.tint} aria-hidden="true">
  <img src={p.url} alt="" />
</span>
