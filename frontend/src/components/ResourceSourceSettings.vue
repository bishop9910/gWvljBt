<script setup lang="ts">
import { computed, reactive, shallowRef, watch } from "vue";
import { NButton, NInput, NSwitch, useMessage } from "naive-ui";
import { api, errorText } from "../lib/api";
import { configStore } from "../state/config";
import type { ResourceSource } from "../lib/resource-search";

const props = defineProps<{ source: ResourceSource }>();
const message = useMessage();
const touchgal = computed(() => props.source === "touchgal");
const title = computed(() => touchgal.value ? "TouchGal" : "鲲 Galgame");
const fallback = computed(() => touchgal.value ? "https://www.touchgal.pro/" : "https://www.kungal.com/");
const form = reactive({ url: "", cookie: "", token: "", includeNSFW: false });
const saving = shallowRef(false);
const testing = shallowRef(false);
const status = shallowRef("");
const failed = shallowRef(false);
const saved = computed(() => {
  const cfg = configStore.data;
  return touchgal.value
    ? { url: cfg.touchgalUrl || fallback.value, cookie: cfg.touchgalCookie || "", token: cfg.touchgalToken || "", includeNSFW: !!cfg.touchgalIncludeNsfw }
    : { url: cfg.kungalUrl || fallback.value, cookie: "", token: "", includeNSFW: !!cfg.kungalIncludeNsfw };
});
watch(() => JSON.stringify(saved.value), () => Object.assign(form, saved.value), { immediate: true });
const dirty = computed(() => JSON.stringify(form) !== JSON.stringify(saved.value));

function validSite(value: string): boolean {
  try {
    const url = new URL(value || fallback.value);
    return ["http:", "https:"].includes(url.protocol) && !!url.hostname && !url.username && !url.password && !url.search && !url.hash && ["", "/"].includes(url.pathname);
  } catch { return false; }
}
async function save(): Promise<boolean> {
  if (!validSite(form.url.trim())) { message.warning("请填写完整的 HTTP(S) 站点根地址，不要包含页面路径或参数"); return false; }
  saving.value = true;
  try {
    const cfg = configStore.data;
    const fields = touchgal.value
      ? { touchgalUrl: form.url.trim() || fallback.value, touchgalCookie: form.cookie.trim(), touchgalToken: form.token.trim(), touchgalIncludeNsfw: form.includeNSFW }
      : { kungalUrl: form.url.trim() || fallback.value, kungalIncludeNsfw: form.includeNSFW };
    // Provider fields are committed together; never test with a partially typed URL or Cookie.
    await api.config.setAll({ ...cfg, ...fields });
    const confirmed = await api.config.get();
    configStore.data = confirmed;
    Object.assign(form, saved.value);
    status.value = "设置已保存"; failed.value = false;
    return true;
  } catch (err) { status.value = errorText(err); failed.value = true; return false; }
  finally { saving.value = false; }
}
async function test() {
  if (testing.value || saving.value) return;
  if (dirty.value && !(await save())) return;
  testing.value = true; status.value = "正在测试连接…"; failed.value = false;
  try { status.value = touchgal.value ? await api.touchgal.ping() : await api.kungal.ping(); }
  catch (err) { status.value = errorText(err); failed.value = true; }
  finally { testing.value = false; }
}
async function openSite() {
  const url = saved.value.url;
  try { await api.games.openUrl(url); } catch (err) { message.error(errorText(err)); }
}
</script>

<template>
  <section class="provider" :aria-label="`${title} 设置`">
    <header class="provider__head"><h2>{{ title }}</h2><span>{{ touchgal ? '找资源 · 新站 touchgal.pro' : '找资源 · 默认来源' }}</span></header>
    <p class="provider__intro">{{ touchgal ? '作为补充来源，先尝试内置搜索；若遇站点验证，可在浏览器继续搜索。通常可以将高级会话设置留空。' : '默认优先使用鲲 Galgame 的公开接口，无需 Cookie 或登录令牌。' }}</p>
    <label class="provider__field"><span>站点地址</span><n-input v-model:value="form.url" :placeholder="fallback" :disabled="saving || testing" :aria-label="`${title} 站点地址`" /></label>
    <details v-if="touchgal" class="provider__advanced">
      <summary>高级会话设置（可选）</summary>
      <p class="provider__hint">仅在需要已有登录会话时填写。浏览器可能没有生成 Cookie；填写会话也不能保证通过站点验证。网页搜索使用浏览器自己的登录状态。</p>
      <label class="provider__field"><span>浏览器 Cookie（可选）</span><n-input v-model:value="form.cookie" type="password" show-password-on="click" placeholder="当前 TouchGal 站点的 Cookie，没有可留空" :disabled="saving || testing" aria-label="TouchGal Cookie" /></label>
      <label class="provider__field"><span>登录令牌（可选）</span><n-input v-model:value="form.token" type="password" show-password-on="click" placeholder="kun-galgame-patch-moe-token，不登录可留空" :disabled="saving || testing" aria-label="TouchGal 登录令牌" /></label>
    </details>
    <div class="provider__toggle"><span>包含成人作品</span><n-switch v-model:value="form.includeNSFW" :disabled="saving || testing" :aria-label="`${title} 包含成人作品`" /></div>
    <p class="provider__hint">{{ touchgal ? '该偏好只影响内置搜索，且需要有效登录会话和站点权限；网页中的内容偏好请在网站设置。站内托管文件请在原帖获取。' : '只影响鲲 Galgame 搜索。获取链接需要手动点击，并计入该站下载次数。' }}</p>
    <div class="provider__actions">
      <n-button size="small" type="primary" :loading="saving" :disabled="!dirty || saving || testing" @click="save">保存 {{ title }} 设置</n-button>
      <n-button size="small" :loading="testing" :disabled="saving || testing" @click="test">{{ dirty ? '保存并测试连接' : '测试连接' }}</n-button>
      <n-button size="small" text :disabled="saving" @click="openSite">打开站点</n-button>
    </div>
    <p v-if="status" class="provider__status" :class="{ 'is-error': failed }" role="status">{{ status }}</p>
  </section>
</template>

<style scoped>
.provider { padding: 24px 0; border-top: 1px solid var(--gv-border); }
.provider__head { display: flex; align-items: baseline; gap: 16px; flex-wrap: wrap; }
.provider__head h2 { margin: 0; font: 500 var(--gv-fs-subhead)/1.5 var(--gv-font-display); }
.provider__head > span { color: var(--gv-text-faint); font-size: var(--gv-fs-caption); }
.provider__intro, .provider__hint { font-size: var(--gv-fs-label); color: var(--gv-text-faint); line-height: 1.8; max-width: 680px; }
.provider__intro { margin: 10px 0 20px; }
.provider__advanced { margin-top: 18px; padding: 14px 16px; border: 1px solid var(--gv-border); }
.provider__advanced summary { cursor: pointer; color: var(--gv-text-dim); font-size: var(--gv-fs-label); }
.provider__field { display: grid; grid-template-columns: 154px minmax(0, 520px); align-items: center; gap: 16px; margin: 16px 0; }
.provider__field > span, .provider__toggle { color: var(--gv-text-dim); font-size: var(--gv-fs-body); }
.provider__toggle { display: flex; align-items: center; gap: 24px; margin: 18px 0; }
.provider__actions { display: flex; gap: 12px; align-items: center; flex-wrap: wrap; margin-top: 18px; }
.provider__status { color: var(--gv-success); font-size: var(--gv-fs-label); line-height: 1.7; overflow-wrap: anywhere; }
.provider__status.is-error { color: var(--gv-danger); }
@media(max-width: 1050px) { .provider__field { grid-template-columns: 1fr; gap: 8px; } }
</style>
