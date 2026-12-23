<script setup lang="ts">
defineProps<{ done: boolean }>();
</script>
<template>
  <div class="link" aria-hidden="true">
    <div class="tile">
      <img src="/logo.svg" width="51" height="51" alt="" />
    </div>
    <div class="join">
      <svg
        width="19"
        height="19"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="2"
        stroke-linecap="round"
        stroke-linejoin="round"
      >
        <path
          id="symbol"
          :d="done ? 'M5 12l5 5L20 7' : 'M4 12h15m-6-6 6 6-6 6'"
        />
      </svg>
    </div>
    <div class="tile">
      <svg
        width="43"
        height="43"
        viewBox="0 0 48 48"
        fill="none"
        stroke="currentColor"
        stroke-width="2.7"
        stroke-linecap="round"
        stroke-linejoin="round"
      >
        <rect x="5" y="7" width="38" height="28" rx="6" />
        <path d="M24 35v6m-8 0h16M15 17l5 5-5 5m10-1h7" />
      </svg>
    </div>
  </div>
</template>
