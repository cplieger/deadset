<script setup lang="ts">
const started = 1;
</script>

<template>
  <IconLogo />
  <main-menu :since="started" />
  <p>{{ formatDay(started) }}</p>
</template>
