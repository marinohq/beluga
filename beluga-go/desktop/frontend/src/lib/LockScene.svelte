<script lang="ts">
  // The picture of the locked screen: Balu under water, guarding what is locked; with the key once someone opens it. Own
  // drawing in the theme's colours, static, says nothing the words beside it don't.
  import key from "../../../../../assets/emotes/belu-key.svg";
  import lock from "../../../../../assets/emotes/belu-lock.svg";

  let { opening }: { opening: boolean } = $props();
  const balu = $derived(opening ? key : lock);
</script>

<div class="scene" aria-hidden="true">
  <svg viewBox="0 0 480 640" preserveAspectRatio="xMidYMid slice">
    <circle class="scene-sun" cx="352" cy="112" r="62" />
    <path class="scene-1" d="M-400 152C-340 132-300 170-240 152S-140 132-80 152 20 170 80 152 180 132 240 152 340 170 400 152 500 132 560 152 660 170 720 152 820 132 880 152V640H-400Z" />
    <path class="scene-2" d="M-400 250C-330 226-270 268-190 248S-60 226 20 248 150 268 230 246 360 226 440 250 580 270 660 248 800 228 880 250V640H-400Z" />
    <path class="scene-3" d="M-400 552C-320 520-220 560-130 540S20 500 110 532 250 566 330 536 430 500 520 530 700 560 880 528V640H-400Z" />
    <g class="scene-kelp">
      <path d="M46 640C30 590 66 566 48 520S64 452 46 414" />
      <path d="M48 556C70 546 78 530 76 512M50 500C32 492 24 478 26 460" />
      <path d="M92 640C82 604 104 586 94 548S104 500 96 480" />
      <path d="M430 640C446 596 412 570 430 526S414 470 428 436" />
      <path d="M428 566C406 556 398 540 400 522M426 508C446 500 452 486 450 468" />
    </g>
    <g class="scene-air">
      <circle cx="120" cy="300" r="13" /><circle cx="148" cy="268" r="7" /><circle cx="112" cy="250" r="5" />
      <circle cx="384" cy="330" r="10" /><circle cx="404" cy="300" r="5" />
    </g>
  </svg>
  {#key balu}<img class="moment" src={balu} alt="" />{/key}
</div>
