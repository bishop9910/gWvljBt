import { computed, onUnmounted, shallowRef, watch } from "vue";
import { api, errorText } from "../lib/api";
import type { ResourceEntry, ResourceHit, ResourceSource } from "../lib/resource-search";
import { languageLabel, platformLabel, resourceKindLabel } from "../lib/resource-search";
import { configStore, patchConfig } from "../state/config";

// Owns browse requests across source/query/selection changes. A late response may
// finish in the backend, but cannot replace the current source's visible data.
export function useResourceFinder() {
  const source = shallowRef<ResourceSource>("kungal");
  const query = shallowRef("");
  const includeNSFW = computed(() => source.value === "kungal" ? !!configStore.data.kungalIncludeNsfw : !!configStore.data.touchgalIncludeNsfw);
  const hits = shallowRef<ResourceHit[]>([]);
  const resources = shallowRef<ResourceEntry[]>([]);
  const activeId = shallowRef("");
  const loading = shallowRef(false);
  const resLoading = shallowRef(false);
  const searched = shallowRef(false);
  const error = shallowRef("");
  const searchPage = shallowRef(1);
  const searchTotal = shallowRef(0);
  const resourcePage = shallowRef(1);
  const resourceTotal = shallowRef(0);
  const onlyWindows = shallowRef(false);
  const onlyChinese = shallowRef(false);
  const kind = shallowRef("");
  const hideExpired = shallowRef(false);
  let epoch = 0;
  let selection = 0;
  let lastQuery = "";

  const filteredResources = computed(() => {
    if (source.value !== "kungal") return resources.value;
    return resources.value.filter((item) =>
      (!onlyWindows.value || item.platforms.includes("win")) &&
      (!onlyChinese.value || item.languages.some((value) => value === "zh-cn" || value === "zh-tw")) &&
      (!kind.value || item.kind === kind.value) && (!hideExpired.value || !item.expired),
    ).sort((a, b) => Number(a.expired) - Number(b.expired) || Number(b.platforms.includes("win")) - Number(a.platforms.includes("win")));
  });

  function reset() {
    epoch++; selection++; hits.value = []; resources.value = []; activeId.value = "";
    loading.value = false; resLoading.value = false; searched.value = false; error.value = "";
    searchPage.value = 1; searchTotal.value = 0; resourcePage.value = 1; resourceTotal.value = 0; lastQuery = "";
  }

  async function start(title = "") {
    reset(); source.value = "kungal"; query.value = title;
    if (query.value.trim()) await search();
  }

  async function search(page = 1) {
    const asked = query.value.trim();
    if (!asked) { reset(); return; }
    if (asked !== lastQuery) page = 1;
    const current = ++epoch; selection++;
    const provider = source.value;
    lastQuery = asked; loading.value = true; resLoading.value = false; error.value = "";
    activeId.value = ""; hits.value = []; resources.value = []; searchTotal.value = 0; resourceTotal.value = 0;
    resourcePage.value = 1; searched.value = false; searchPage.value = page;
    try {
      if (provider === "kungal") {
        const response = await api.kungal.search(asked, page, includeNSFW.value);
        if (current !== epoch) return;
        hits.value = (response.items ?? []).map((item) => ({
          id: item.id, name: item.name, image: item.cover, rating: item.rating, pageUrl: item.pageUrl,
          subtitle: [item.originalName !== item.name ? item.originalName : "", item.developer, item.releaseDate].filter(Boolean).join(" · "),
        }));
        searchTotal.value = response.total;
      } else {
        const response = await api.touchgal.searchPage(asked, page);
        if (current !== epoch) return;
        hits.value = (response.items ?? []).map((item) => ({ id: String(item.id), name: item.name, image: item.banner, rating: item.rating, pageUrl: item.pageUrl, subtitle: [item.language, item.platform].filter(Boolean).join(" · ") }));
        searchTotal.value = response.total;
      }
    } catch (err) { if (current === epoch) error.value = errorText(err); }
    finally { if (current === epoch) { loading.value = false; searched.value = true; } }
  }

  async function loadResources(id: string, page = 1) {
    const current = ++selection; const scope = epoch; const provider = source.value;
    activeId.value = id; resourcePage.value = page; resources.value = []; resourceTotal.value = 0; resLoading.value = true; error.value = "";
    try {
      if (provider === "kungal") {
        const response = await api.kungal.resources(id, page);
        if (current !== selection || scope !== epoch) return;
        resources.value = (response.items ?? []).map((item) => {
          const languages = item.languages ?? [];
          const platforms = item.platforms ?? [];
          const providers = item.providers ?? [];
          return {
          id: item.id, name: item.name || resourceKindLabel(item.kind), kind: item.kind, kindLabel: resourceKindLabel(item.kind),
          languages, languageLabel: languageLabel(languages), platforms, platformLabel: platformLabel(platforms),
          providers, size: item.size, note: item.note, expired: item.state === "expired", updatedAt: item.updatedAt, pageUrl: item.pageUrl, links: [],
          };
        });
        resourceTotal.value = response.total;
      } else {
        const response = (await api.touchgal.resources(Number(id))) ?? [];
        if (current !== selection || scope !== epoch) return;
        resources.value = response.map((item) => ({
          id: String(item.id), name: item.name || item.section || "资源", kind: item.type, kindLabel: item.type,
          languages: [], languageLabel: item.language, platforms: [], platformLabel: item.platform, providers: [], size: "", note: item.note,
          expired: false, updatedAt: item.createdAt, pageUrl: item.pageUrl, links: (item.links ?? []).map((link) => ({ url: link.url, storage: link.storage, size: link.size, code: link.code, password: link.password, expired: false, notice: link.notice })),
        }));
        resourceTotal.value = response.length;
      }
    } catch (err) { if (current === selection && scope === epoch) error.value = errorText(err); }
    finally { if (current === selection && scope === epoch) resLoading.value = false; }
  }

  function switchSource(next: ResourceSource) {
    if (source.value === next) return;
    source.value = next; reset();
    if (query.value.trim()) void search();
  }
  async function changeNSFW(value: boolean) {
    try {
      await patchConfig(source.value === "kungal" ? "kungalIncludeNsfw" : "touchgalIncludeNsfw", value);
      reset(); if (query.value.trim()) void search();
    } catch (err) { error.value = errorText(err); }
  }
  watch(() => {
    const cfg = configStore.data;
    return JSON.stringify(source.value === "kungal" ? [cfg.kungalUrl, cfg.kungalIncludeNsfw] : [cfg.touchgalUrl, cfg.touchgalCookie, cfg.touchgalToken, cfg.touchgalIncludeNsfw]);
  }, reset, { flush: "sync" });
  watch(query, reset, { flush: "sync" });
  onUnmounted(reset);
  return { source, query, includeNSFW, hits, resources, filteredResources, activeId, loading, resLoading, searched, error, searchPage, searchTotal, resourcePage, resourceTotal,
    onlyWindows, onlyChinese, kind, hideExpired, reset, start, search, loadResources, switchSource, changeNSFW };
}
