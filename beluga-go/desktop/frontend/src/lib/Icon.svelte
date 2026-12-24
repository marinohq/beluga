<script lang="ts" module>
  import add from "../../../../../assets/icons/add.svg";
  import more from "../../../../../assets/icons/more.svg";
  import { paths } from "./svg";

  const drawn = Object.fromEntries(
    Object.entries(
      import.meta.glob<string>("../../../../../assets/brand/ui-icons/*.svg", { eager: true, query: "?raw", import: "default" }),
    ).map(([file, svg]) => [file.replace(/^.*\/|\.svg$/g, ""), paths(svg)]),
  );
  // Traced icons from the brand sheet are filled in one colour; a mask lets them follow the text colour.
  const traced: Record<string, string> = { add, more };
</script>

<script lang="ts">
  let { name, size = "1.4rem" }: { name: string; size?: string } = $props();
</script>

{#if traced[name]}
  <span class="icon icon-mask" aria-hidden="true" style:width={size} style:height={size} style:mask-image="url({traced[name]})"></span>
{:else}
  <svg class="icon" aria-hidden="true" viewBox="0 0 24 24" width={size} height={size}>
    {#each drawn[name] ?? [] as d (d)}<path {d} />{/each}
  </svg>
{/if}
