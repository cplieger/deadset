<script setup lang="ts">
const started = 1;
</script>

<template>
  <IconLogo />
  <main-menu :since="started" class="formatYear" />
  <component :is="'side-bar'" />
  <p>{{ formatDay(started) }}</p>
</template>
