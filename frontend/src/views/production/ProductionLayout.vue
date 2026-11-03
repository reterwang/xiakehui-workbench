<template>
  <div class="production-layout">
    <RouterView v-slot="{ Component, route }">
      <Transition name="production-route" mode="out-in">
        <component :is="Component" :key="route.path" />
      </Transition>
    </RouterView>
  </div>
</template>

<script setup lang="ts">
import { RouterView } from 'vue-router'
</script>

<style scoped>
.production-layout {
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
</style>

<style>
.production-route-enter-active,
.production-route-leave-active {
  transition: opacity 0.18s ease, transform 0.18s ease;
}

.production-route-enter-from {
  opacity: 0;
  transform: translateY(4px);
}

.production-route-leave-to {
  opacity: 0;
  transform: translateY(-2px);
}

@media (prefers-reduced-motion: reduce) {
  .production-route-enter-active,
  .production-route-leave-active {
    transition: none;
  }
}
</style>
