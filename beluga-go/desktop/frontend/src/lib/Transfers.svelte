<script lang="ts">
  import sad from "../../../../../assets/emotes/belu-sad.svg";
  import { formatSize, percent } from "./format";
  import type { Transfer } from "./chat";

  interface Props {
    transfers: Transfer[];
    name: string;
    onanswer: (id: string, accept: boolean) => void;
    onshow: (id: string) => void;
  }
  let { transfers, name, onanswer, onshow }: Props = $props();
</script>

{#if transfers.length}
  <ul class="transfers" aria-label="Files">
    {#each transfers as t (t.id)}
      <li class="transfer" class:failed={t.status === "failed"} class:out={t.direction === "out"}>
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
            <button type="button" onclick={() => onanswer(t.id, false)}>Decline</button>
            <button type="button" class="primary" onclick={() => onanswer(t.id, true)}>Accept</button>
          {:else if t.status === "done" && t.saved}
            <button type="button" onclick={() => onshow(t.id)}>Show in folder</button>
          {/if}
        </div>
      </li>
    {/each}
  </ul>
{/if}
