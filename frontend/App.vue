<script setup lang="ts">
import { ref, onMounted, onUnmounted } from "vue";
import { call } from "./api";
import Setup from "./Setup.vue";
import Assistant from "./Assistant.vue";
const info = ref<Awaited<ReturnType<typeof call<"boot">>>>();
const runtime = window.runtime;
const maximised = ref(false),
  failure = ref(false);
async function resize() {
  if (runtime) maximised.value = await runtime.WindowIsMaximised();
}
onMounted(async () => {
  try {
    info.value = await call("boot");
    await resize();
    window.addEventListener("resize", resize);
  } catch {
    failure.value = true;
  }
});
onUnmounted(() => window.removeEventListener("resize", resize));
</script>
<template>
  <div
    v-if="info"
    class="shell"
    :class="{ rounded: runtime && info.platform === 'windows' && !maximised }"
  >
    <header id="titlebar" :class="{ mac: info.platform === 'darwin' }">
      <div>
        <img
          src="/logo.svg"
          width="28"
          height="28"
          alt=""
          draggable="false"
        />人民的AI
      </div>
      <nav v-if="runtime && info.platform === 'windows'" id="controls">
        <button aria-label="最小化" @click="runtime.WindowMinimise()">−</button>
        <button
          aria-label="最大化或还原"
          @click="runtime.WindowToggleMaximise()"
        >
          {{ maximised ? "❐" : "□" }}
        </button>
        <button aria-label="关闭" @click="runtime.Quit()">×</button>
      </nav>
    </header>
    <Setup v-if="info.setup" />
    <Assistant v-else :version="info.version" />
  </div>
  <p v-else-if="failure" role="alert">无法加载助手，请重新打开应用。</p>
</template>
<style>
html,
body,
#app {
  height: 100%;
  margin: 0;
  background: transparent;
}
.shell {
  height: 100%;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  background:
    radial-gradient(
      ellipse 90% 310px at 50% 90px,
      #daf6ef 0%,
      #eff9f6 60%,
      transparent 100%
    ),
    #f6f8f8;
}
.rounded {
  border-radius: 22px;
}
#titlebar {
  --wails-draggable: drag;
}
#controls,
#controls button {
  --wails-draggable: no-drag;
}
#controls button {
  font-size: 20px;
}
</style>
