<script setup lang="ts">
import { Written } from "./money.ts";
import { Shown } from "./money.ts";

const written = `${new Written()}`;
const shown = new Shown();
</script>

<template>
  <p :title="written">{{ shown }}</p>
</template>
