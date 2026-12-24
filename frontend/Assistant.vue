<script setup lang="ts">
import { computed, ref, onMounted, onUnmounted, nextTick } from "vue";
import { call, type Status } from "./api";
import { prompts } from "./prompts";
import ImageOption from "./ImageOption.vue";
import Hero from "./Hero.vue";
defineProps<{ version: string }>();
type Confirm = keyof typeof prompts;
type Task = Confirm | "accept" | "cancel" | "check" | "test";
const status = ref<Status>({
  id: "",
  suffix: "",
  configured: false,
  problem: "",
});
const incoming = computed(() => !!status.value.id);
const configured = computed(() => status.value.configured);
const ready = computed(() => incoming.value && !!status.value.suffix);
const failed = computed(() => !incoming.value && !!status.value.problem);
const heading = computed(() =>
  ready.value
    ? configured.value
      ? "更换当前密钥"
      : "接入人民的AI"
    : incoming.value
      ? "正在接收密钥"
      : failed.value
        ? "暂时无法一键导入"
        : configured.value
          ? "已完成配置"
          : "准备就绪",
);
const lead = computed(() =>
  ready.value
    ? "请先退出 ChatGPT，核对下方密钥尾号后再确认。"
    : incoming.value
      ? "请在浏览器中允许访问本机，或取消后重新导入。"
      : failed.value
        ? status.value.problem
        : configured.value
          ? "如需更换密钥，请在网页「使用密钥」中点击「一键导入」。"
          : "回到网页，在「使用密钥」中点击「一键导入」。",
);
const state = computed(() =>
  ready.value
    ? "••••  " + status.value.suffix
    : incoming.value
      ? "等待网页发送"
      : configured.value
        ? "已配置"
        : failed.value
          ? "未连接"
          : "等待导入",
);
const images = ref(false);
async function loadProfile() {
  const profile = await call("profile");
  model.value = profile.model;
  images.value = profile.images;
}
const busy = ref(false),
  expanded = ref(false),
  bad = ref(false);
const message = ref(""),
  key = ref(""),
  model = ref(""),
  licenses = ref("");
const prompt = ref<Confirm>(),
  back = ref<HTMLButtonElement>(),
  result = ref<HTMLElement>(),
  extra = ref<HTMLElement>(),
  headline = ref<HTMLElement>();
let revision = 0,
  polling = false,
  timer: number,
  previous: HTMLElement | null;
async function expand() {
  expanded.value = !expanded.value;
  await nextTick();
  extra.value?.scrollIntoView({ block: "nearest" });
}
async function poll() {
  if (busy.value || polling || prompt.value) return;
  const stamp = revision;
  polling = true;
  try {
    const s = await call("status");
    if (stamp !== revision || busy.value || prompt.value) return;
    const changed = s.id !== status.value.id;
    status.value = s;
    if (changed) {
      expanded.value = false;
      if (s.id) {
        key.value = "";
        message.value = "";
      }
      await nextTick();
      headline.value?.focus({ preventScroll: true });
      if (headline.value?.closest("main"))
        headline.value.closest("main")!.scrollTop = 0;
    }
  } catch {
    if (stamp === revision) {
      message.value = "连接中断，请重新打开应用。";
      bad.value = true;
    }
  } finally {
    polling = false;
  }
}
function dismiss() {
  prompt.value = undefined;
  nextTick(() => previous?.focus());
}
async function run(action: Task, confirmed = false) {
  if (busy.value) return;
  if (action in prompts && !confirmed) {
    previous = document.activeElement as HTMLElement;
    prompt.value = action as Confirm;
    await nextTick();
    back.value?.focus();
    return;
  }
  const id = status.value.id;
  if ((action === "accept" || action === "cancel") && !id) return;
  if (confirmed) dismiss();
  busy.value = true;
  revision++;
  bad.value = false;
  message.value =
    action === "accept"
      ? "正在测试连接并备份配置…"
      : action === "cancel"
        ? ""
        : "正在处理…";
  try {
    const manual = ["apply", "update", "test"].includes(action);
    const r = await call(
      action,
      manual ? key.value.trim() : "",
      manual ? model.value.trim() : "",
      id,
      images.value,
    );
    message.value = r.message;
    bad.value = r.error;
    if (!r.error && ["accept", "apply", "update", "restore"].includes(action)) {
      key.value = "";
      expanded.value = false;
      await loadProfile();
    }
  } catch {
    bad.value = true;
    message.value = "操作未完成，请重新打开应用。";
  } finally {
    busy.value = false;
    await poll();
    await nextTick();
    if (message.value) result.value?.scrollIntoView({ block: "nearest" });
  }
}
async function showLicenses() {
  try {
    if (!licenses.value) licenses.value = (await call("licenses")).text;
  } catch {
    licenses.value = "无法读取许可文件。";
  }
}
function keyboard(e: KeyboardEvent) {
  if (e.key !== "Escape") return;
  if (prompt.value) dismiss();
  else if (incoming.value) run("cancel");
}
onMounted(async () => {
  window.addEventListener("keydown", keyboard);
  timer = window.setInterval(poll, 900);
  void poll();
  try {
    await loadProfile();
  } catch {
    message.value = "请在「更多设置」中手动填写模型。";
  }
});
onUnmounted(() => {
  clearInterval(timer);
  window.removeEventListener("keydown", keyboard);
});
</script>
<template>
  <main :inert="!!prompt">
    <section
      id="import"
      :class="{ idle: !incoming }"
      aria-labelledby="headline"
    >
      <div class="hero">
        <Hero :done="configured && !incoming" />
        <h1 id="headline" ref="headline" aria-live="polite" tabindex="-1">
          {{ heading }}
        </h1>
        <p id="lead">{{ lead }}</p>
      </div>
      <div class="card">
        <div class="row">
          <span>接入应用</span><strong>ChatGPT 桌面端 · Codex</strong>
        </div>
        <div class="row">
          <span>服务地址</span><strong>codex.404exception.cn</strong>
        </div>
        <div class="row">
          <span>{{
            ready ? "本次密钥" : incoming ? "导入状态" : "配置状态"
          }}</span>
          <div
            class="pill"
            id="state"
            :class="{ failed: failed && !configured }"
          >
            {{ state }}
          </div>
        </div>
        <ImageOption v-if="ready" v-model="images" :disabled="busy" />
        <button
          v-if="ready"
          class="primary"
          id="primary"
          :disabled="busy"
          @click="run('accept')"
        >
          {{ configured ? "确认更换密钥" : "确认接入" }}
        </button>
      </div>
      <small class="note">自动备份原设置 · {{ images ? "生图密钥会明文写入 config.toml" : "密钥保存于系统凭据库" }}</small>
      <button
        v-if="incoming"
        id="cancel"
        :disabled="busy"
        @click="run('cancel')"
      >
        取消导入
      </button>
    </section>
    <div role="status" id="result" ref="result" :class="{ bad }">
      {{ message }}
    </div>
    <footer>
      <div class="actions">
        <button
          id="more"
          :disabled="busy"
          :aria-expanded="expanded"
          @click="expand"
        >
          {{ expanded ? "收起设置" : "更多设置" }}</button
        ><button :disabled="busy" @click="run('zh')">启用中文</button>
      </div>
      <span>测试版 {{ version }}</span>
    </footer>
    <div v-if="expanded" id="extra" ref="extra">
      <form
        v-if="!incoming"
        class="settings"
        @submit.prevent="run(configured ? 'update' : 'apply')"
      >
        <label for="key">接口密钥</label
        ><input
          id="key"
          type="password"
          :disabled="busy"
          v-model="key"
          maxlength="2048"
          autocomplete="off"
          spellcheck="false"
          :placeholder="
            configured ? '留空保留当前密钥' : '粘贴人民的AI密钥'
          "
        />
        <label for="model">默认模型</label
        ><input
          id="model"
          :disabled="busy"
          v-model="model"
          maxlength="100"
          autocomplete="off"
          spellcheck="false"
          placeholder="输入模型名称"
        />
        <ImageOption v-model="images" :disabled="busy" />
        <div class="form-actions">
          <button :disabled="busy" type="button" id="test" @click="run('test')">
            测试连接</button
          ><button class="primary" :disabled="busy">
            {{ configured ? "保存配置" : "备份并接入" }}
          </button>
        </div>
      </form>
      <div class="actions">
        <button
          v-if="configured && !incoming"
          :disabled="busy"
          @click="run('restore')"
        >
          恢复原配置</button
        ><button :disabled="busy" @click="run('check')">检查本机配置</button>
      </div>
      <details @toggle="showLicenses">
        <summary>开源许可</summary>
        <pre style="white-space: pre-wrap; overflow-wrap: anywhere">{{
          licenses
        }}</pre>
      </details>
    </div>
  </main>
  <div
    v-if="prompt"
    id="ask"
    role="alertdialog"
    aria-modal="true"
    aria-labelledby="prompt"
    aria-describedby="detail"
  >
    <div class="card">
      <h2 id="prompt">{{ prompts[prompt][0] }}</h2>
      <p id="detail">
        {{ prompts[prompt][1] }}
        <template v-if="images && (prompt === 'apply' || prompt === 'update')">
          启用生图会将密钥明文写入 config.toml。
        </template>
      </p>
      <div class="actions">
        <button id="back" ref="back" @click="dismiss">取消</button
        ><button class="primary" @click="run(prompt, true)">
          {{ prompts[prompt][2] }}
        </button>
      </div>
    </div>
  </div>
</template>
