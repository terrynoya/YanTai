<script setup lang="ts">
import { ref } from 'vue'
import { RouterView } from 'vue-router'
import { onLeaseStolen } from './session'

const banner = ref('')
onLeaseStolen((msg) => {
  banner.value = msg
})

function reload() {
  window.location.reload()
}
</script>

<template>
  <div v-if="banner" class="lease-banner">
    {{ banner }}
    <button type="button" @click="reload">刷新</button>
  </div>
  <RouterView />
</template>
