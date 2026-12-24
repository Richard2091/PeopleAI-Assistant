<script setup lang="ts">
const images = defineModel<boolean>({ required: true });
defineProps<{ disabled: boolean }>();
</script>

<template>
  <label class="image-option">
    <input type="checkbox" v-model="images" :disabled="disabled" />
    启用 Codex 生图
    <small>开启后密钥将明文保存到 config.toml，请勿分享该文件。</small>
  </label>
</template>

<style scoped>
label.image-option {
  display: grid;
  grid-template-columns: auto 1fr;
  align-items: center;
  gap: 4px 8px;
  cursor: pointer;
  text-align: left;
}
.image-option input[type="checkbox"] {
  width: 16px;
  height: 16px;
  margin: 0;
  accent-color: #147867;
}
.image-option small {
  grid-column: 2;
  color: #885019;
  font-size: 12px;
}
</style>
