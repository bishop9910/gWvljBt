<script setup lang="ts">
import { computed } from "vue";
import { NButton, NIcon, useMessage } from "naive-ui";
import { CopyOutline, OpenOutline } from "@vicons/ionicons5";
import { api, errorText } from "../lib/api";
import { formatDate } from "../lib/format";
import { webResourceURL, type ResourceDownload, type ResourceEntry, type ResourceSource } from "../lib/resource-search";

const props = defineProps<{ resource: ResourceEntry; source: ResourceSource; download?: ResourceDownload; pending?: boolean; error?: string }>();
const emit = defineEmits<{ requestLinks: [id: string] }>();
const message = useMessage();
const links = computed(() => props.source === "kungal" ? props.download?.links ?? [] : props.resource.links);
async function open(url: string) {
  if (!webResourceURL(url)) { message.warning("此链接请复制到对应下载工具中使用"); return; }
  try { await api.games.openUrl(url); } catch (err) { message.error(errorText(err)); }
}
async function copy(value: string) {
  try { await navigator.clipboard.writeText(value); message.success("已复制"); }
  catch { message.warning("复制失败，请选中下方文本手动复制"); }
}
</script>

<template>
  <li class="resource">
    <div class="resource__head">
      <strong class="resource__name">{{ resource.name }}</strong>
      <span v-if="resource.kindLabel" class="tag">{{ resource.kindLabel }}</span>
      <span v-if="resource.languageLabel" class="tag">{{ resource.languageLabel }}</span>
      <span v-if="resource.expired" class="resource__expired">站点标记失效</span>
    </div>
    <p v-if="resource.size || resource.platformLabel || resource.providers.length" class="resource__meta">
      {{ [resource.platformLabel, resource.size, resource.providers.join(' / ')].filter(Boolean).join(' · ') }}
    </p>
    <p v-if="resource.note" class="resource__note">{{ resource.note }}</p>
    <div v-if="resource.pageUrl || source === 'kungal'" class="resource__actions">
      <n-button v-if="source === 'kungal' && !download" size="small" :loading="pending" :disabled="pending" @click="emit('requestLinks', resource.id)">{{ error ? '重试获取链接' : '获取链接' }}</n-button>
      <button type="button" class="mini" @click="open(resource.pageUrl)"><n-icon :component="OpenOutline" />查看原帖</button>
      <span v-if="resource.updatedAt" class="resource__date">更新于 {{ formatDate(resource.updatedAt) }}</span>
    </div>
    <p v-if="error" class="resource__error" role="alert">{{ error }}</p>
    <p v-if="source === 'kungal' && !download" class="resource__hint">点击后获取链接，并计入站点下载次数；不会下载文件。</p>
    <div v-if="download?.code || download?.password" class="resource__secrets">
      <div v-if="download.code"><span>提取码</span><code>{{ download.code }}</code><button class="mini" type="button" @click="copy(download.code)">复制</button></div>
      <div v-if="download.password"><span>解压密码</span><code>{{ download.password }}</code><button class="mini" type="button" @click="copy(download.password)">复制</button></div>
    </div>
    <ul v-if="links.length" class="resource__links">
      <li v-for="(link, index) in links" :key="index" class="link" :class="{ 'link--expired': link.expired }">
        <div class="link__head"><span>{{ link.storage || '网盘' }}</span><span v-if="link.size">{{ link.size }}</span><span v-if="link.expired" class="resource__expired">站点标记此链接失效</span></div>
        <span v-if="link.url" class="link__url">{{ link.url }}</span>
        <p v-if="link.notice" class="resource__hint">{{ link.notice }}</p>
        <div v-if="link.code || link.password" class="resource__secrets">
          <div v-if="link.code"><span>提取码</span><code>{{ link.code }}</code><button class="mini" type="button" @click="copy(link.code)">复制</button></div>
          <div v-if="link.password"><span>解压密码</span><code>{{ link.password }}</code><button class="mini" type="button" @click="copy(link.password)">复制</button></div>
        </div>
        <div class="link__actions">
          <button v-if="webResourceURL(link.url)" type="button" class="mini" @click="open(link.url)"><n-icon :component="OpenOutline" />打开</button>
          <span v-else-if="link.url" class="resource__hint">复制到对应下载工具使用</span>
          <button v-if="link.url" type="button" class="mini" @click="copy(link.url)"><n-icon :component="CopyOutline" />复制链接</button>
        </div>
      </li>
    </ul>
  </li>
</template>

<style scoped>
.resource { padding: 14px 2px; border-bottom: 1px solid var(--gv-border); }
.resource__head { display: flex; align-items: baseline; flex-wrap: wrap; gap: 6px; }
.resource__name { color: var(--gv-text); font-size: var(--gv-fs-body); font-weight: 500; overflow-wrap: anywhere; }
.tag { border: 1px solid var(--gv-border); padding: 1px 5px; font-size: var(--gv-fs-caption); color: var(--gv-text-faint); }
.resource__meta, .resource__date, .resource__hint { font-size: var(--gv-fs-caption); color: var(--gv-text-faint); line-height: 1.6; }
.resource__meta { margin: 6px 0; }
.resource__note { margin: 8px 0; font-size: var(--gv-fs-label); line-height: 1.7; color: var(--gv-text-dim); white-space: pre-wrap; overflow-wrap: anywhere; max-height: 160px; overflow: auto; user-select: text; }
.resource__actions, .link__actions { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; margin-top: 10px; }
.resource__date { margin-left: auto; }
.resource__expired { color: var(--gv-warn); font-size: var(--gv-fs-caption); }
.resource__error { color: var(--gv-danger); font-size: var(--gv-fs-label); overflow-wrap: anywhere; }
.resource__links { list-style: none; margin: 10px 0 0; padding: 0; display: flex; flex-direction: column; gap: 8px; }
.link { padding: 8px 10px; border: 1px solid var(--gv-border); }
.link__head { display: flex; gap: 8px; flex-wrap: wrap; font-size: var(--gv-fs-caption); color: var(--gv-text-dim); }
.link__url { display: block; margin-top: 5px; overflow-wrap: anywhere; color: var(--gv-text-dim); font: var(--gv-fs-caption)/1.65 var(--gv-mono); user-select: text; }
.link--expired .link__url { text-decoration: line-through; color: var(--gv-text-faint); }
.link__actions { justify-content: flex-end; margin-top: 6px; }
.resource__secrets { display: flex; flex-direction: column; gap: 4px; margin-top: 10px; }
.resource__secrets > div { display: flex; align-items: baseline; gap: 8px; flex-wrap: wrap; font-size: var(--gv-fs-caption); color: var(--gv-text-faint); }
.resource__secrets code { font-family: var(--gv-mono); color: var(--gv-text); overflow-wrap: anywhere; user-select: text; }
.mini { display: inline-flex; align-items: center; gap: 4px; padding: 2px 5px; background: none; border: 1px solid transparent; color: var(--gv-text-dim); font: inherit; font-size: var(--gv-fs-caption); cursor: pointer; }
.mini:hover { color: var(--gv-accent); border-color: var(--gv-accent-line); }
</style>
