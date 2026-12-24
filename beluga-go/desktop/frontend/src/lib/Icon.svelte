<script lang="ts" module>
  import add from "../../../../../assets/icons/add.svg";
  import more from "../../../../../assets/icons/more.svg";
  import { paths } from "./svg";

  const drawn = Object.fromEntries(
    Object.entries(
      import.meta.glob<string>("../../../../../assets/brand/ui-icons/*.svg", { eager: true, query: "?raw", import: "default" }),
    ).map(([file, svg]) => [file.replace(/^.*\/|\.svg$/g, ""), paths(svg)]),
  );
  // Small marks for the line under a message, in the marker style of ui-icons/.
  const marks: Record<string, string[]> = {
    clock: ["M12 3.4c4.9-.1 8.7 3.7 8.6 8.6 0 4.8-3.8 8.7-8.6 8.6-4.8 0-8.7-3.8-8.6-8.6 0-4.8 3.8-8.5 8.6-8.6Z", "M12 7.4v4.9l3.3 1.9"],
    check: ["M4.6 12.7 9.7 17.8 19.5 6.6"],
    checks: ["M2.2 12.9 6.9 17.6 15.6 7", "M11.6 16.6 12.7 17.7 21.6 7"],
  };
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
    {#each drawn[name] ?? marks[name] ?? [] as d (d)}<path {d} />{/each}
  </svg>
{/if}
