<script lang="ts">
  import sad from "../../../../../assets/emotes/belu-sad.svg";
  import { formatSize, percent } from "./format";
  import type { Transfer } from "./chat";

  interface Props {
    transfers: Transfer[];
    name: string;
    /** false: it didn't work, the offer is still there. */
    onanswer: (id: string, accept: boolean) => unknown;
    onshow: (id: string) => void;
    /** The last offer was answered: where the keyboard goes. */
    ondone?: () => void;
  }
  let { transfers, name, onanswer, onshow, ondone = () => {} }: Props = $props();

  // One answer for each offer. The keyboard goes on to the next offer's words, never to its Accept: one more Enter must
  // not take a file nobody looked at (QA S7).
  let answered: Record<string, boolean> = $state({});
  let list: HTMLElement | undefined = $state();
  async function answer(t: Transfer, accept: boolean) {
    if (answered[t.id]) return;
    answered[t.id] = true;
    if (list?.contains(document.activeElement)) {
      const left = transfers.filter((x) => x.status === "offered" && !answered[x.id]);
      const after = left.find((x) => transfers.indexOf(x) > transfers.indexOf(t)) ?? left[0];
      const row = after && [...list.children].find((e) => (e as HTMLElement).dataset.id === after.id);
      if (row) (row as HTMLElement).focus();
      else ondone();
    }
    if ((await onanswer(t.id, accept)) === false) answered[t.id] = false;
  }
</script>

{#if transfers.length}
  <ul class="transfers" aria-label="Files" bind:this={list}>
    {#each transfers as t (t.id)}
      <!-- svelte-ignore a11y_no_noninteractive_tabindex (it takes the keyboard after the offer above it was answered) -->
      <li class="transfer" data-id={t.id} tabindex={t.status === "offered" ? -1 : undefined} class:failed={t.status === "failed"} class:out={t.direction === "out"}>
        {#if t.status === "failed"}<img class="emote small-emote" src={sad} alt="" />{/if}
        <div class="t-main">
          <span class="t-name" dir="auto" title={t.name}>{t.name}</span>
          <span class="t-meta">
            {#if t.status === "offered"}
              {name} wants to send you this file ({formatSize(t.size)}).
            {:else if t.status === "active"}
              {t.direction === "out" ? "Sending" : "Receiving"} · {formatSize(t.done)} of {formatSize(t.size)}
            {:else if t.status === "done"}
              {t.direction === "out" ? "Sent" : "Received"} · {formatSize(t.size)}
            {:else}
              {t.error || (t.direction === "out" ? "Not sent: the transfer stopped or was declined." : "The transfer stopped.")}
            {/if}
          </span>
          {#if t.status === "active"}
            <progress max="100" value={percent(t.done, t.size)} aria-label="{t.name}: {percent(t.done, t.size)}%"></progress>
          {/if}
        </div>
        <div class="t-actions">
          {#if t.status === "offered"}
            <button type="button" data-once disabled={answered[t.id]} onclick={() => answer(t, false)}>Decline</button>
            <button type="button" class="primary" data-once disabled={answered[t.id]} onclick={() => answer(t, true)}>Accept</button>
          {:else if t.status === "done" && t.saved}
            <button type="button" onclick={() => onshow(t.id)}>Show in folder</button>
          {/if}
        </div>
      </li>
    {/each}
  </ul>
{/if}
