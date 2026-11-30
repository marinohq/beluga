<script lang="ts">
  // "Protect this computer" from the welcome screen: the same card, on its own.
  import Dialog from "./Dialog.svelte";
  import ProtectionCard from "./ProtectionCard.svelte";
  import type { Protection } from "./protection";
  import type { ProtectionFlow } from "./protection-flow.svelte";

  let { protection, flow, onclose }: { protection: Protection; flow: ProtectionFlow; onclose: () => void } = $props();
</script>

<Dialog title="Protect this computer" {onclose}>
  <ProtectionCard {protection} {flow} />
</Dialog>
