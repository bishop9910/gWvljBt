<script setup lang="ts">
import { computed, onUnmounted, ref, shallowRef, watch } from "vue";
import { NButton, NInput, NPopconfirm, NSpin, useMessage } from "naive-ui";
import { api, errorText, onSavesChanged } from "../lib/api";
import type { SaveBackup, SaveCandidate, SaveLocation } from "../lib/types";
import { timeAgo } from "../lib/format";

const props = defineProps<{ gameId: number; running: boolean }>();
const message = useMessage();
const locations = ref<SaveLocation[]>([]);
const backups = ref<SaveBackup[]>([]);
const candidates = ref<SaveCandidate[]>([]);
const busy = shallowRef(false);
const loading = shallowRef(true);
const error = shallowRef("");
const searched = shallowRef(false);
const label = shallowRef("");
const manualPath = shallowRef("");
const showAll = shallowRef(false);
const visibleBackups = computed(() => showAll.value ? backups.value : backups.value.slice(0, 5));
let loadVersion = 0;
async function load() {
  const version = ++loadVersion;
  try {
    const [nextLocations, nextBackups] = await Promise.all([api.saves.locations(props.gameId), api.saves.list(props.gameId)]);
    if (version !== loadVersion) return;
    locations.value = nextLocations ?? []; backups.value = nextBackups ?? []; error.value = "";
  } catch (err) { if (version === loadVersion) error.value = errorText(err); }
  finally { if (version === loadVersion) loading.value = false; }
}
watch(() => props.gameId, () => {
  loading.value = true; searched.value = false; candidates.value = []; label.value = ""; manualPath.value = ""; void load();
}, { immediate: true });
const stop = onSavesChanged((id) => { if (id === props.gameId) void load(); });
onUnmounted(() => { stop(); loadVersion++; });
async function act(work: () => Promise<unknown>, success?: string) {
  if (busy.value) return;
  busy.value = true;
  try { await work(); await load(); if (success) message.success(success); }
  catch (err) { message.error(errorText(err)); }
  finally { busy.value = false; }
}
function add(path: string) {
  return act(async () => { await api.saves.addLocation(props.gameId, path); manualPath.value = ""; }, "已确认位置，退出游戏后将自动备份");
}
function pick() {
  return act(async () => { const path = await api.saves.pickLocation(); if (path) manualPath.value = path; });
}
function discover() {
  return act(async () => { candidates.value = (await api.saves.candidates(props.gameId)) ?? []; searched.value = true; });
}
function backup() {
  return act(async () => { await api.saves.backup(props.gameId, label.value); label.value = ""; }, "存档已备份并保留");
}
function open(path: string) { void api.games.openPath(path).catch((err) => message.error(errorText(err))); }
function removeLocation(id: number) { return act(() => api.saves.removeLocation(props.gameId, id), "已移除位置，历史备份仍然保留"); }
function pinBackup(item: SaveBackup) { return act(() => api.saves.pin(props.gameId, item.id, !item.pinned)); }
function restoreBackup(id: number) { return act(() => api.saves.restore(props.gameId, id), "存档已恢复"); }
function deleteBackup(id: number) { return act(() => api.saves.remove(props.gameId, id), "备份已删除"); }
function bytes(value: number) { return value >= 1048576 ? `${(value / 1048576).toFixed(1)} MiB` : `${Math.max(1, Math.round(value / 1024))} KiB`; }
function date(value: string) { return new Date(value).toLocaleString("zh-CN"); }
</script>

<template>
  <section class="saves" aria-label="存档备份">
    <header class="saves__head">
      <div><h3>给进度留个底</h3><p>确认存档位置后，每次退出游戏都会检查变化并自动备份。</p></div>
      <n-button size="small" :disabled="busy || running" @click="discover">查找可能的位置</n-button>
    </header>
    <n-spin :show="loading">
      <p v-if="error" class="saves__error">{{ error }} <n-button text size="tiny" @click="load">重试</n-button></p>
      <p v-if="!locations.length" class="saves__intro">还没有确认存档位置。选中实际保存进度的文件夹，可添加多个位置。</p>
      <ul v-else class="locations">
        <li v-for="location in locations" :key="location.id">
          <div><span class="confirmed">已确认</span><button class="path" type="button" @click="open(location.path)">{{ location.path }}</button></div>
          <n-popconfirm :disabled="busy || running" @positive-click="removeLocation(location.id)">
            <template #trigger><n-button text size="tiny" :disabled="busy || running">移除</n-button></template>
            移除后不再备份这个位置；引用它的历史备份将无法直接恢复。确认？
          </n-popconfirm>
        </li>
      </ul>
      <div class="add-location">
        <n-input v-model:value="manualPath" size="small" placeholder="选择或粘贴存档文件夹路径" :disabled="busy || running" aria-label="存档目录路径" @keyup.enter="manualPath.trim() && add(manualPath)" />
        <n-button size="small" :disabled="busy || running" @click="pick">浏览</n-button>
        <n-button size="small" :disabled="busy || running || !manualPath.trim()" @click="add(manualPath)">确认位置</n-button>
      </div>
      <div v-if="searched" class="candidates">
        <p class="saves__muted">以下只是候选，请检查是否有你的存档。找不到时可手动选择。</p>
        <p v-if="!candidates.length" class="saves__muted">没有找到匹配目录，请手动指定存档位置。</p>
        <div v-for="candidate in candidates" :key="candidate.path" class="candidate">
          <div><button type="button" class="path" @click="open(candidate.path)">{{ candidate.path }}</button><small>{{ candidate.reason }}</small></div>
          <n-button size="tiny" :disabled="busy || running || locations.some((item) => item.path.toLowerCase() === candidate.path.toLowerCase())" @click="add(candidate.path)">确认是存档</n-button>
        </div>
      </div>
      <div class="backup-action">
        <n-input v-model:value="label" size="small" placeholder="备份备注，例如：进入个人线之前" :maxlength="200" :disabled="busy || running || !locations.length" aria-label="备份备注" />
        <n-button size="small" type="primary" :loading="busy" :disabled="busy || running || !locations.length" @click="backup">立即备份</n-button>
      </div>
      <p v-if="running" class="saves__muted">游戏正在运行，退出后会自动备份；运行期间暂停手动备份和恢复。</p>
      <p class="saves__muted">自动备份保留最近 10 份；手动备份和标记保留的备份不会自动清理。内容不变时跳过自动备份。</p>
      <div v-if="backups.length" class="backup-list">
        <article v-for="item in visibleBackups" :key="item.id" class="backup">
          <div class="backup__description">
            <strong>{{ item.label || (item.automatic ? '退出游戏后自动备份' : '手动备份') }}</strong>
            <small :title="date(item.createdAt)">{{ timeAgo(item.createdAt) }} · {{ item.fileCount }} 个文件 · {{ bytes(item.size) }} <span v-if="item.pinned" class="confirmed">· 已保留</span></small>
          </div>
          <div class="backup__actions">
            <n-button v-if="item.automatic" size="tiny" text :disabled="busy" @click="pinBackup(item)">{{ item.pinned ? '取消保留' : '保留' }}</n-button>
            <n-popconfirm :disabled="busy || running" @positive-click="restoreBackup(item.id)">
              <template #trigger><n-button size="tiny" :disabled="busy || running">恢复</n-button></template>
              恢复到 {{ date(item.createdAt) }} 的进度？会先备份当前存档，再覆盖备份中的文件；当前额外文件会保留。
            </n-popconfirm>
            <n-popconfirm :disabled="busy" @positive-click="deleteBackup(item.id)">
              <template #trigger><n-button size="tiny" text type="error" :disabled="busy">删除</n-button></template>
              永久删除这份备份？游戏当前存档不受影响。
            </n-popconfirm>
          </div>
        </article>
        <n-button v-if="backups.length > 5" text size="small" @click="showAll = !showAll">{{ showAll ? '收起' : `查看全部 ${backups.length} 份备份` }}</n-button>
      </div>
      <p v-else class="saves__muted">还没有备份。确认位置后，可以先手动备份一份试试。</p>
    </n-spin>
  </section>
</template>

<style scoped>
.saves { padding: 20px; background: var(--gv-surface); border: 1px solid var(--gv-border); border-radius: var(--gv-radius); }
.saves__head { display: flex; justify-content: space-between; align-items: flex-start; gap: 16px; margin-bottom: 16px; }
.saves__head h3 { margin: 0 0 6px; color: var(--gv-text); font: 500 var(--gv-fs-title)/1.5 var(--gv-font-display); }
.saves__head p, .saves__muted { margin: 8px 0; font-size: var(--gv-fs-label); line-height: 1.7; color: var(--gv-text-faint); }
.saves__error { color: var(--gv-danger); }
.saves__intro { padding: 12px 0; color: var(--gv-text-dim); }
.locations { list-style: none; margin: 0 0 14px; padding: 0; }
.locations li, .candidate { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 10px 0; border-bottom: 1px solid var(--gv-border); }
.locations li > div, .candidate > div { min-width: 0; }
.confirmed { color: var(--gv-success); font-size: var(--gv-fs-caption); margin-right: 8px; }
.path { border: 0; background: none; padding: 0; text-align: left; color: var(--gv-text-dim); font-family: var(--gv-mono); font-size: var(--gv-fs-label); overflow-wrap: anywhere; cursor: pointer; }
.path:hover { color: var(--gv-accent); }
.add-location, .backup-action { display: flex; align-items: center; gap: 8px; }
.backup-action { margin-top: 22px; }
.candidates { margin-top: 16px; padding: 12px; background: var(--gv-surface-2); border-radius: var(--gv-radius-sm); }
.candidate small { display: block; color: var(--gv-text-faint); margin-top: 4px; }
.backup { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 14px 0; border-top: 1px solid var(--gv-border); }
.backup__description { min-width: 0; }
.backup__description strong { font-size: var(--gv-fs-body); font-weight: 500; overflow-wrap: anywhere; }
.backup__description small { display: block; color: var(--gv-text-faint); margin-top: 5px; }
.backup__actions { display: flex; gap: 10px; align-items: center; flex: none; }
@media (max-width: 1150px) { .saves__head, .backup { align-items: flex-start; flex-direction: column; } }
</style>
