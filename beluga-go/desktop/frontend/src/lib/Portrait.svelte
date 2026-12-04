<script lang="ts">
  // The contact's own picture or Balu. Decoration: the words beside it say the name and whether they are online.
  import { face, portrait as drawn } from "./portrait";

  let { short, online, portrait = "", picture = "" }: { short: string; online: boolean; portrait?: string; picture?: string } = $props();
  // A picture that doesn't load (gone, or refused by the checks) shows the Balu instead.
  let broken = $state("");
  const f = $derived(face(short, portrait, picture === broken ? "" : picture));
  const tint = $derived(f.kind === "balu" ? f.tint : drawn(short).tint);
</script>

<span class="presence" class:away={!online} class:photo={f.kind === "picture"} style:--tint={tint} aria-hidden="true">
  <img src={f.url} alt="" onerror={() => (broken = picture)} />
</span>
