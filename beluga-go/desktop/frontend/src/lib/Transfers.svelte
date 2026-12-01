<script lang="ts">
  import { untrack } from "svelte";
  import sad from "../../../../../assets/emotes/belu-sad.svg";
  import Icon from "./Icon.svelte";
  import { formatSize, percent } from "./format";
  import { isExecutableName, type Transfer } from "./chat";

  interface Props {
    transfers: Transfer[];
    name: string;
    /** false: it didn't work, the offer is still there. */
    onanswer: (id: string, accept: boolean) => unknown;
    onshow: (id: string) => void;
    ondismiss?: (id: string) => void;
    /** The last offer was answered: where the keyboard goes. */
    ondone?: () => void;
  }
  let { transfers, name, onanswer, onshow, ondismiss = () => {}, ondone = () => {} }: Props = $props();

  // One answer for each offer. The keyboard goes on to the next offer's words, never to its Accept: one more Enter must
  // not take a file nobody looked at (QA S7). Accept also ignores clicks/presses for 500 ms after the rows moved for any
  // other reason than an answer: a new offer, or an older one that it pushes up, must not land under a click that was
  // meant for something else (QA S8).
  const ACCEPT_GUARD_MS = 500;
  let answered: Record<string, boolean> = $state({});
  let movedAt = 0;
  let rows = new Map<string, Transfer["status"]>();
  $effect.pre(() => {
    const now = new Map(transfers.map((t) => [t.id, t.status]));
    untrack(() => {
      const ids = new Set([...rows.keys(), ...now.keys()]);
      const ours = (id: string) => rows.get(id) === "offered" && answered[id];
      if ([...ids].some((id) => rows.get(id) !== now.get(id) && !ours(id))) movedAt = performance.now();
      rows = now;
    });
  });

  let list: HTMLElement | undefined = $state();
  async function answer(t: Transfer, accept: boolean) {
    if (answered[t.id]) return;
    if (accept && performance.now() - movedAt < ACCEPT_GUARD_MS) return;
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
              {t.error || (t.direction === "out" ? "Not sent: the transfer stopped or was declined." : "The transfer stopped. If the connection broke, it will try again automatically.")}
            {/if}
          </span>
          {#if t.status === "offered" && isExecutableName(t.name)}
            <span class="t-warn">Only accept files you expect.</span>
          {/if}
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
          {:else if t.status === "failed"}
            <button type="button" class="icon-btn" aria-label="Dismiss {t.name}" title="Dismiss" onclick={() => ondismiss(t.id)}><Icon name="close" size="1.1rem" /></button>
          {/if}
        </div>
      </li>
    {/each}
  </ul>
{/if}
