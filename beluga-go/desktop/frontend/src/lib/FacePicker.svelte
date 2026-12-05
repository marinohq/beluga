<script lang="ts">
  // Your picture (Settings > You): one of the drawn Balus in a colour, or a photo of yours. Contacts see it the next
  // time they're connected. A photo is made into a small square on this computer first, without its location or
  // camera data.
  import Portrait from "./Portrait.svelte";
  import { chosen, poses, tints } from "./portrait";
  import * as node from "./node";

  interface Props {
    short: string;
    portrait?: string;
    picture?: string;
    onchange: (info: node.Info) => void;
  }
  let { short, portrait = "", picture = "", onchange }: Props = $props();
  let busy = $state(false);
  let note = $state("");
  // The colour the pose buttons show: the chosen Balu's, else the first.
  const current = $derived(chosen(portrait));
  const tintIndex = $derived(current ? tints.indexOf(current.tint) : 0);

  async function run(f: () => Promise<node.Info>, done: string) {
    if (busy) return;
    busy = true;
    note = "";
    try {
      onchange(await f());
      note = done;
    } catch (err) {
      note = node.errorText(err);
    } finally {
      busy = false;
    }
  }
  const choose = (pose: string, tint: number) => run(() => node.setPortrait(`${pose}-${tint}`), "Saved. Your contacts will see it.");
</script>

<section class="setting face-picker" aria-labelledby="face-label">
  <div class="face-now">
    <span class="face-big"><Portrait {short} online={true} {portrait} {picture} /></span>
    <div>
      <h3 id="face-label">Your picture</h3>
      <p class="muted small" aria-live="polite">{note || "Pick a Balu or use a photo. Your contacts see it."}</p>
    </div>
  </div>
  <div class="face-poses" role="radiogroup" aria-label="Balu">
    {#each poses as pose (pose)}
      <button
        type="button"
        role="radio"
        aria-checked={!picture && current?.pose === pose}
        aria-label={pose}
        title={pose}
        disabled={busy}
        onclick={() => choose(pose, tintIndex)}
      >
        <Portrait short="" online={true} portrait={`${pose}-${tintIndex}`} />
      </button>
    {/each}
  </div>
  <div class="face-tints" role="radiogroup" aria-label="Colour">
    {#each tints as tint, i (tint)}
      <button
        type="button"
        role="radio"
        class="swatch"
        style:--tint={tint}
        aria-checked={!picture && !!current && tintIndex === i}
        aria-label={`Colour ${i + 1}`}
        disabled={busy}
        onclick={() => choose(current?.pose ?? poses[0], i)}
      ></button>
    {/each}
  </div>
  <div class="face-actions">
    <button type="button" disabled={busy} onclick={() => run(node.pickPicture, "")}>Use a photo…</button>
    {#if portrait || picture}
      <button type="button" disabled={busy} onclick={() => run(() => node.setPortrait(""), "Back to the Balu from your ID.")}>Reset</button>
    {/if}
  </div>
</section>
