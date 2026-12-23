<script setup lang="ts">
/** Shared finder; browsing and link issuance have separate lifetimes. */
import { computed, nextTick, onUnmounted, ref, shallowRef, watch } from "vue";
import { NButton, NCheckbox, NIcon, NInput, NModal, NSelect, useMessage } from "naive-ui";
import { OpenOutline, SearchOutline } from "@vicons/ionicons5";
import ResourceEntryCard from "./ResourceEntryCard.vue";
import { useResourceFinder } from "../composables/useResourceFinder";
import { useResourceDownloads } from "../composables/useResourceDownloads";
import { api, errorText } from "../lib/api";
import { resourceKindOptions, touchgalSearchURL } from "../lib/resource-search";
import { configStore } from "../state/config";
import { closeTouchgal, uiStore } from "../state/ui";

const message = useMessage();
const inputEl = ref<{ focus?: () => void } | null>(null);
const {
  source, query, includeNSFW, hits, resources, filteredResources, activeId, loading, resLoading, searched, error,
  searchPage, searchTotal, resourcePage, resourceTotal, onlyWindows, onlyChinese, kind, hideExpired,
  reset, start, search, loadResources, switchSource, changeNSFW,
} = useResourceFinder();
const { downloads, pending, errors, fetch: fetchLinks, reset: resetDownloads } = useResourceDownloads();
const sourceName = computed(() => source.value === "kungal" ? "鲲 Galgame" : "TouchGal");
const activeHit = computed(() => hits.value.find((item) => item.id === activeId.value));
const touchgalFallback = computed(() => source.value === "touchgal" && !!error.value);
const browserSearchBusy = shallowRef(false);

async function submitSearch() {
  if (!query.value.trim()) { message.warning("先填一个作品标题"); inputEl.value?.focus?.(); return; }
  await search();
}
async function openPage(url: string) {
  try { await api.games.openUrl(url); return true; } catch (err) { message.error(errorText(err)); return false; }
}
function openSite() { void openPage(source.value === "kungal" ? configStore.data.kungalUrl || "https://www.kungal.com/" : configStore.data.touchgalUrl || "https://www.touchgal.pro/"); }
async function browserSearch() {
  if (browserSearchBusy.value) return;
  browserSearchBusy.value = true;
  try {
    const url = touchgalSearchURL(configStore.data.touchgalUrl);
    const keyword = query.value.trim();
    let copied = false;
    if (keyword) {
      try { await navigator.clipboard.writeText(keyword); copied = true; } catch { /* The keyword remains selectable in the panel. */ }
    }
    if (await openPage(url)) {
      if (copied) message.success("已复制关键词，请在 TouchGal 网页搜索框粘贴并搜索", { duration: 6000 });
      else if (keyword) message.warning("已打开搜索页，复制未成功，请手动复制面板里的关键词", { duration: 6000 });
    }
  } catch (err) { message.error(errorText(err)); }
  finally { browserSearchBusy.value = false; }
}
const searchMaxPage = computed(() => source.value === "kungal" ? 833 : 500);
watch(() => configStore.data.kungalUrl, resetDownloads);
watch(() => uiStore.touchgalOpen, (open) => {
  resetDownloads();
  if (!open) { reset(); return; }
  void start(uiStore.touchgalTitle || "");
  if (!query.value.trim()) void nextTick(() => inputEl.value?.focus?.());
}, { immediate: true });
onUnmounted(resetDownloads);
</script>

<template>
  <n-modal :show="uiStore.touchgalOpen" :mask-closable="true" :auto-focus="false" @update:show="(value: boolean) => !value && closeTouchgal()">
    <div class="finder" role="dialog" aria-labelledby="resource-finder-title" aria-modal="true">
      <header class="finder__head">
        <div><h2 id="resource-finder-title">找资源</h2><p>链接来自 {{ sourceName }}，文件由原站和网盘提供。</p></div>
        <button type="button" class="finder__close" @click="closeTouchgal">关闭</button>
      </header>
      <div class="sources" role="group" aria-label="资源来源">
        <button type="button" class="source" :class="{ 'is-active': source === 'kungal' }" :aria-pressed="source === 'kungal'" @click="switchSource('kungal')">鲲 Galgame · 优先</button>
        <button type="button" class="source" :class="{ 'is-active': source === 'touchgal' }" :aria-pressed="source === 'touchgal'" @click="switchSource('touchgal')">TouchGal</button>
        <span class="sources__note">{{ source === 'kungal' ? '默认优先搜索，无需填写 Cookie' : '补充来源，遇验证可在浏览器继续搜索' }}</span>
      </div>
      <form class="finder__bar" @submit.prevent="submitSearch">
        <n-input ref="inputEl" v-model:value="query" placeholder="输入作品标题，回车搜索" aria-label="搜索作品标题" :maxlength="107" />
        <n-button type="primary" attr-type="submit" :loading="loading" :disabled="loading"><template #icon><n-icon :component="SearchOutline" /></template>搜索</n-button>
        <n-button quaternary @click="openSite"><template #icon><n-icon :component="OpenOutline" /></template>打开站点</n-button>
        <n-button v-if="source === 'touchgal'" quaternary :loading="browserSearchBusy" :disabled="browserSearchBusy" @click="browserSearch">网页搜索</n-button>
      </form>
      <div class="finder__preferences">
        <n-checkbox :checked="includeNSFW" @update:checked="changeNSFW">包含成人作品</n-checkbox>
        <span>{{ source === 'kungal' ? '作品按相关度排列；资源优先展示 Windows 和站点标记有效的条目。' : 'TouchGal 的成人内容受登录会话和站点权限限制，开关与鲲 Galgame 独立保存。' }}</span>
      </div>
      <p v-if="source === 'touchgal' && !error" class="finder__notice">先尝试内置搜索；若遇站点验证，可使用网页搜索。网页搜索会复制当前关键词并打开 TouchGal 搜索页。</p>
      <section v-if="touchgalFallback" class="finder__fallback" role="status" aria-label="TouchGal 浏览器搜索">
        <h3>在浏览器继续找资源</h3>
        <p>{{ error }}</p>
        <p v-if="query.trim()">搜索关键词：<span class="finder__keyword">{{ query.trim() }}</span></p>
        <p>点击后打开 TouchGal 搜索页，粘贴关键词即可搜索。也可以保留关键词，切回鲲 Galgame。</p>
        <div class="finder__fallback-actions">
          <n-button type="primary" :loading="browserSearchBusy" :disabled="browserSearchBusy" @click="browserSearch">{{ query.trim() ? '复制关键词并打开 TouchGal' : '打开 TouchGal 搜索页' }}</n-button>
          <n-button @click="switchSource('kungal')">用鲲 Galgame 搜索</n-button>
          <n-button v-if="activeHit" quaternary @click="openPage(activeHit.pageUrl)">查看原帖</n-button>
        </div>
      </section>
      <p v-else-if="error" class="finder__error" role="alert">{{ error }} <button type="button" class="finder__text" @click="activeHit ? openPage(activeHit.pageUrl) : openSite()">{{ activeHit ? '查看原帖' : '打开站点' }}</button></p>
      <div v-if="!touchgalFallback || hits.length" class="finder__body">
        <section class="finder__col" aria-label="作品搜索结果" :aria-busy="loading">
          <h3 class="finder__label">作品 <span v-if="searched && !loading">{{ searchTotal }} 个</span></h3>
          <div v-if="loading" class="finder__empty">正在搜索 {{ sourceName }}…</div>
          <div v-else-if="!hits.length" class="finder__empty">{{ searched ? (error ? '搜索失败，请重试或打开站点。' : '没有匹配作品，试试原名或别名。') : '输入标题，选择要找的作品。' }}</div>
          <ul v-else class="finder__hits">
            <li v-for="hit in hits" :key="`${source}-${hit.id}`" class="hit" :class="{ 'is-active': hit.id === activeId }">
              <button type="button" class="hit__main" :aria-pressed="hit.id === activeId" @click="loadResources(hit.id)">
                <img v-if="hit.image" class="hit__image" :src="hit.image" alt="" loading="lazy" referrerpolicy="no-referrer" />
                <span class="hit__text"><span class="hit__name">{{ hit.name }}</span><span class="hit__meta" :title="hit.subtitle">{{ hit.subtitle || '—' }}</span></span>
                <span v-if="hit.rating" class="hit__rate">{{ hit.rating.toFixed(1) }}</span>
              </button>
              <button type="button" class="hit__open" :aria-label="`在浏览器查看${hit.name}`" title="查看原帖" @click="openPage(hit.pageUrl)"><n-icon :component="OpenOutline" /></button>
            </li>
          </ul>
          <nav v-if="searchTotal > 12" class="pager" aria-label="作品分页">
            <n-button size="tiny" :disabled="loading || searchPage <= 1" @click="search(searchPage - 1)">上一页</n-button>
            <span>{{ searchPage }} / {{ Math.min(searchMaxPage, Math.ceil(searchTotal / 12)) }}</span>
            <n-button size="tiny" :disabled="loading || searchPage * 12 >= searchTotal || searchPage >= searchMaxPage" @click="search(searchPage + 1)">下一页</n-button>
          </nav>
        </section>
        <section class="finder__col finder__col--resources" aria-label="作品资源" :aria-busy="resLoading">
          <h3 class="finder__label">资源 <span v-if="activeId && !resLoading">{{ resourceTotal }} 条</span></h3>
          <div v-if="source === 'kungal' && activeId" class="filters">
            <n-select v-model:value="kind" :options="resourceKindOptions" size="small" aria-label="资源类型" class="filters__kind" />
            <n-checkbox v-model:checked="onlyWindows">Windows</n-checkbox>
            <n-checkbox v-model:checked="onlyChinese">中文</n-checkbox>
            <n-checkbox v-model:checked="hideExpired">隐藏失效</n-checkbox>
          </div>
          <p v-if="source === 'kungal' && resourceTotal > 50" class="finder__page-note">筛选和排序作用于当前页的资源，其他资源可翻页查看。</p>
          <div v-if="resLoading" class="finder__empty">读取资源中…</div>
          <div v-else-if="!filteredResources.length" class="finder__empty">{{ !activeId ? '左侧选择一部作品。' : error ? '资源读取失败，请重试或查看原帖。' : resources.length ? '当前筛选没有匹配资源，试试调整筛选条件。' : '这部作品没有公开资源。' }}</div>
          <ul v-else class="finder__resources">
            <ResourceEntryCard v-for="entry in filteredResources" :key="`${source}-${entry.id}`" :resource="entry" :source="source" :download="source === 'kungal' ? downloads[entry.id] : undefined" :pending="pending[entry.id]" :error="errors[entry.id]" @request-links="fetchLinks" />
          </ul>
          <nav v-if="source === 'kungal' && resourceTotal > 50" class="pager" aria-label="资源分页">
            <n-button size="tiny" :disabled="resLoading || resourcePage <= 1" @click="loadResources(activeId, resourcePage - 1)">上一页</n-button>
            <span>{{ resourcePage }} / {{ Math.min(200, Math.ceil(resourceTotal / 50)) }}</span>
            <n-button size="tiny" :disabled="resLoading || resourcePage * 50 >= resourceTotal || resourcePage >= 200" @click="loadResources(activeId, resourcePage + 1)">下一页</n-button>
          </nav>
        </section>
      </div>
    </div>
  </n-modal>
</template>

<style scoped>
.finder { width: min(1040px, 94vw); height: min(760px, 86vh); display: flex; flex-direction: column; gap: 12px; padding: 20px; background: var(--gv-surface); border: 1px solid var(--gv-border-strong); border-radius: var(--gv-radius); box-shadow: var(--gv-shadow-2); }
.finder__head { display: flex; align-items: flex-start; justify-content: space-between; gap: 16px; padding-bottom: 12px; border-bottom: 1px solid var(--gv-border); }
.finder__head h2 { margin: 0; font: 600 var(--gv-fs-subhead)/1.5 var(--gv-font-display); }
.finder__head p { margin: 4px 0 0; font-size: var(--gv-fs-label); color: var(--gv-text-faint); }
.finder__close, .finder__text { border: 0; background: none; padding: 0; color: var(--gv-text-dim); font: inherit; font-size: var(--gv-fs-label); cursor: pointer; }
.finder__close:hover, .finder__text:hover { color: var(--gv-accent); }
.sources { display: flex; gap: 18px; align-items: center; flex-wrap: wrap; }
.source { padding: 4px 0 7px; border: 0; border-bottom: 1px solid transparent; background: none; color: var(--gv-text-faint); font: inherit; font-size: var(--gv-fs-body); cursor: pointer; }
.source.is-active { color: var(--gv-text); border-bottom-color: var(--gv-accent); }
.sources__note { margin-left: auto; font-size: var(--gv-fs-caption); color: var(--gv-text-faint); }
.finder__bar { display: flex; align-items: center; gap: 8px; }
.finder__preferences { display: flex; flex-wrap: wrap; gap: 12px; align-items: center; }
.finder__preferences > span, .finder__page-note { color: var(--gv-text-faint); font-size: var(--gv-fs-caption); line-height: 1.6; }
.finder__notice, .finder__error { margin: 0; padding: 7px 10px; border-left: 2px solid var(--gv-warn); background: color-mix(in srgb, var(--gv-warn) 8%, transparent); font-size: var(--gv-fs-label); line-height: 1.6; color: var(--gv-text-dim); }
.finder__error { border-color: var(--gv-danger); background: color-mix(in srgb, var(--gv-danger) 8%, transparent); }
.finder__fallback { padding: 18px; border: 1px solid var(--gv-border-strong); background: var(--gv-surface-2); overflow: auto; }
.finder__fallback h3 { margin: 0 0 10px; color: var(--gv-text); font-size: var(--gv-fs-body); font-weight: 500; }
.finder__fallback p { margin: 8px 0; color: var(--gv-text-dim); font-size: var(--gv-fs-label); line-height: 1.7; overflow-wrap: anywhere; }
.finder__keyword { user-select: text; color: var(--gv-text); }
.finder__fallback-actions { display: flex; flex-wrap: wrap; gap: 10px; margin-top: 16px; }
.finder__body { flex: 1; min-height: 0; display: grid; grid-template-columns: minmax(230px, .85fr) minmax(300px, 1.15fr); gap: 22px; }
.finder__col { display: flex; flex-direction: column; gap: 8px; min-width: 0; min-height: 0; }
.finder__label { margin: 0; color: var(--gv-text-faint); font-size: var(--gv-fs-label); font-weight: 500; }
.finder__label span { margin-left: 6px; font-size: var(--gv-fs-caption); }
.finder__empty { padding: 22px 4px; font-size: var(--gv-fs-label); color: var(--gv-text-faint); border-top: 1px solid var(--gv-border); }
.finder__hits, .finder__resources { flex: 1; min-height: 0; margin: 0; padding: 0; list-style: none; overflow: auto; border-top: 1px solid var(--gv-border); overscroll-behavior: contain; }
.hit { display: flex; align-items: stretch; gap: 4px; border-bottom: 1px solid var(--gv-border); }
.hit.is-active { background: var(--gv-surface-2); }
.hit__main { flex: 1; min-width: 0; display: flex; align-items: center; gap: 10px; padding: 10px 4px; border: 0; background: none; text-align: left; cursor: pointer; }
.hit__image { flex: none; width: 46px; height: 58px; object-fit: cover; border: 1px solid var(--gv-border); }
.hit__text { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 4px; }
.hit__name { font: 500 var(--gv-fs-body)/1.5 var(--gv-font-display); color: var(--gv-text); overflow-wrap: anywhere; }
.hit__meta { color: var(--gv-text-faint); font-size: var(--gv-fs-caption); white-space: nowrap; text-overflow: ellipsis; overflow: hidden; }
.hit__rate { flex: none; color: var(--gv-accent); font-family: var(--gv-mono); font-size: var(--gv-fs-label); }
.hit__open { flex: none; width: 26px; border: 0; background: none; color: var(--gv-text-faint); cursor: pointer; }
.hit__open:hover { color: var(--gv-accent); }
.filters { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.filters__kind { width: 124px; }
.finder__page-note { margin: 0; }
.pager { display: flex; align-items: center; justify-content: space-between; gap: 8px; color: var(--gv-text-faint); font-size: var(--gv-fs-caption); padding-top: 8px; }
@media (max-width: 850px) { .finder { padding: 16px; } .finder__body { gap: 14px; grid-template-columns: minmax(200px,.8fr) minmax(260px,1.2fr); } .sources__note { margin-left: 0; } }
</style>
