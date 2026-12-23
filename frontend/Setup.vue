<script setup lang="ts">
import { ref, onMounted } from "vue";
import { call } from "./api";
const path = ref(""),
  old = ref(""),
  version = ref(""),
  note = ref("");
const busy = ref(false),
  failed = ref(false);
const step = ref<"info" | "install" | "open">("info");
async function proceed(choose = false) {
  if (busy.value) return;
  busy.value = true;
  failed.value = false;
  note.value = "";
  try {
    if (step.value === "info" || choose) {
      const d = await call(choose ? "choose" : "info");
      if (d.problem) throw Error(d.problem);
      path.value = d.path;
      old.value = d.old;
      version.value = d.version;
      if (d.old) note.value = "升级沿用原目录，请先退出旧版助手。";
      step.value = "install";
      return;
    }
    if (step.value === "install") {
      note.value = "正在检查运行状态、复制文件并注册网页入口…";
      const result = await call("install");
      if (result.problem) throw Error(result.problem);
      step.value = "open";
      note.value = "已安装到上方目录。";
      await new Promise((resolve) => setTimeout(resolve, 850));
    }
    const result = await call("open");
    if (result.problem) throw Error(result.problem);
  } catch (e) {
    failed.value = true;
    note.value = e instanceof Error ? e.message : "无法完成操作，请重试。";
  } finally {
    busy.value = false;
  }
}
onMounted(() => proceed());
</script>
<template>
  <main class="setup">
    <img src="/logo.svg" alt="" />
    <h1>
      {{ step === "open" ? "安装完成" : old ? "升级人民的AI" : "安装人民的AI" }}
    </h1>
    <p>
      {{
        old ? "当前版本 " + old + "　→　新版本 " + version : "版本 " + version
      }}
    </p>
    <article>
      <div class="location">
        <small>安装位置</small
        ><button
          v-if="!old && step === 'install'"
          id="choose"
          :disabled="busy"
          @click="proceed(true)"
        >
          更改目录
        </button>
      </div>
      <strong id="path">{{ path }}</strong
      ><small
        >仅为当前用户安装，支持从网页一键导入。<br />保留已有配置和密钥，不会自动切换接入设置。</small
      >
    </article>
    <progress v-if="busy && step === 'install' && note"></progress>
    <p role="status" id="note" :class="{ error: failed }">{{ note }}</p>
    <button id="go" :disabled="busy" @click="proceed()">
      {{
        step === "open"
          ? "打开助手"
          : failed
            ? "重试"
            : old
              ? "立即升级"
              : "开始安装"
      }}
    </button>
    <small>安装完成后将自动打开助手</small>
  </main>
</template>

<style scoped>
main {
  padding: 0 0 12px;
  min-height: 0;
  width: min(86%, 450px);
  margin: 4vh auto 24px;
  text-align: center;
}
img {
  background: white;
  border-radius: 22px;
  width: 78px;
  padding: 8px;
  box-shadow: 0 6px 22px #20655520;
}
h1 {
  font-size: 26px;
  margin: 17px 0 4px;
}
p {
  margin: 0;
  color: #567278;
  font-size: 14px;
}
article {
  margin: 26px 0 16px;
  padding: 20px;
  text-align: left;
  background: white;
  border-radius: 18px;
  border: 1px solid #dfece8;
  box-shadow: 0 8px 26px #29544c08;
}
small {
  display: block;
  color: #567278;
  font-size: 13px;
}
strong {
  font-weight: 500;
  overflow-wrap: anywhere;
  display: block;
  margin: 4px 0 14px;
  padding-bottom: 14px;
  border-bottom: 1px solid #e6eeec;
}
#note {
  min-height: 48px;
  font-size: 14px;
}
#go {
  background: #067967;
  color: white;
  font-weight: 600;
  width: 100%;
  border-radius: 13px;
  padding: 13px;
  margin: 10px 0;
}
#go:hover {
  background: #066958;
}
#go:disabled {
  opacity: 0.6;
  cursor: wait;
}
progress {
  width: 100%;
  height: 8px;
  accent-color: #007d6c;
}
#note.error {
  color: #ac390f;
}
#choose {
  color: #006e60;
  border: 1px solid #b6dcd5;
  background: #f2fbf9;
  border-radius: 9px;
  padding: 5px 13px;
  font-size: 13px;
  font-weight: 600;
}
#choose:hover {
  background: #dff5ef;
}
.location {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
#path {
  font-size: 14px;
  max-height: 84px;
  overflow: auto;
  user-select: text;
}
#choose:disabled {
  opacity: 0.55;
}
</style>
