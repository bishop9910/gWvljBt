<script setup lang="ts">
import { computed, onUnmounted, ref, shallowRef, watch } from "vue";
import { NButton, NInput, NInputNumber, NModal, NPopconfirm, useMessage } from "naive-ui";
import { api, errorText, onPlayChanged } from "../lib/api";
import type { PlaySession } from "../lib/types";

const props = defineProps<{ gameId: number }>();
const emit = defineEmits<{ running: [value: boolean] }>();
const message = useMessage();
const sessions = ref<PlaySession[]>([]);
const note = shallowRef("");
const originalNote = shallowRef("");
const busy = shallowRef(false);
const error = shallowRef("");
const editing = ref<PlaySession | null>(null);
const editMinutes = shallowRef<number | null>(0);
const editNote = shallowRef("");
const showAll = shallowRef(false);
const running = computed(() => sessions.value.find((item) => item.status === "running"));
const visibleSessions = computed(() => sessions.value.slice(0, showAll.value ? 100 : 5));
let version = 0;
async function load(loadNote = false) {
  const current = ++version;
  try {
    const [items, game] = await Promise.all([api.play.sessions(props.gameId), loadNote ? api.games.get(props.gameId) : Promise.resolve(null)]);
    if (current !== version) return;
    sessions.value = items ?? []; error.value = "";
    emit("running", sessions.value.some((item) => item.status === "running"));
    if (game) { note.value = game.resumeNote ?? ""; originalNote.value = note.value; }
  } catch (err) { if (current === version) error.value = errorText(err); }
}
watch(() => props.gameId, () => { note.value = ""; originalNote.value = ""; sessions.value = []; editing.value = null; void load(true); }, { immediate: true });
const stop = onPlayChanged((id) => { if (id === props.gameId) void load(); });
const timer = window.setInterval(() => { void load(); }, 10000);
onUnmounted(() => { version++; stop(); window.clearInterval(timer); });
async function act(work: () => Promise<unknown>) {
  if (busy.value) return;
  busy.value = true;
  try { await work(); await load(); }
  catch (err) { message.error(errorText(err)); }
  finally { busy.value = false; }
}
function saveNote() {
  const value = note.value;
  return act(async () => { await api.play.setResumeNote(props.gameId, value); originalNote.value = value; message.success("续玩提醒已保存"); });
}
function edit(item: PlaySession) { editing.value = item; editMinutes.value = Math.floor(item.seconds / 60); editNote.value = item.note; }
function deleteSession(id: number) { return act(() => api.play.deleteSession(props.gameId, id)); }
function saveEdit() {
  const item = editing.value;
  if (!item || editMinutes.value === null) return;
  const minutes = editMinutes.value;
  return act(async () => { await api.play.updateSession(props.gameId, item.id, minutes, editNote.value); editing.value = null; message.success("会话和累计时长已更新"); });
}
function date(value: string) { return new Date(value).toLocaleString("zh-CN", { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit" }); }
function duration(seconds: number) { const minutes = Math.floor(seconds / 60); return minutes >= 60 ? `${Math.floor(minutes / 60)} 小时 ${minutes % 60} 分` : minutes > 0 ? `${minutes} 分钟` : `${seconds} 秒`; }
</script>

<template>
  <section class="journal" aria-label="续玩提醒与自动计时">
    <header class="journal__head"><h3>下次从这里继续</h3><span v-if="running" class="live">计时中 · {{ duration(running.seconds) }}</span></header>
    <n-input v-model:value="note" type="textarea" placeholder="玩到哪条线、哪个存档，下次要做什么……给自己留句话。" :autosize="{ minRows: 3, maxRows: 7 }" :maxlength="2000" show-count aria-label="续玩提醒" />
    <div class="note-actions"><span>{{ note !== originalNote ? '有未保存的提醒' : '只记录在本机，首页也能看到' }}</span><n-button size="small" :loading="busy" :disabled="busy || note === originalNote" @click="saveNote">保存提醒</n-button></div>
    <div class="journal__subhead"><h4>游玩足迹</h4><small>从这里启动，自动记录；关闭窗口后托盘继续计时。</small></div>
    <p v-if="error" class="journal__error">{{ error }}</p>
    <p v-if="!sessions.length && !error" class="muted">还没有游玩记录。下次从管理器启动游戏，就会开始计时。</p>
    <article v-for="session in visibleSessions" :key="session.id" class="session">
      <div class="session__main">
        <div class="session__title"><time :title="new Date(session.startedAt).toLocaleString()">{{ date(session.startedAt) }}</time><strong>{{ duration(session.seconds) }}</strong><span :class="{ live: session.status === 'running', interrupted: session.status === 'interrupted' }">{{ session.status === 'running' ? '正在游玩' : session.status === 'interrupted' ? '记录中断 · 请核对' : '已结束' }}</span></div>
        <p v-if="session.note" class="session__note">{{ session.note }}</p>
        <p v-if="session.backupError" class="journal__error">退出后备份失败：{{ session.backupError }}</p>
      </div>
      <div v-if="session.status !== 'running'" class="session__actions">
        <n-button text size="tiny" :disabled="busy" @click="edit(session)">修正</n-button>
        <n-popconfirm :disabled="busy" @positive-click="deleteSession(session.id)">
          <template #trigger><n-button text size="tiny" :disabled="busy">删除</n-button></template>
          删除这次记录，并从累计时长中扣除该次已计入的时间？
        </n-popconfirm>
      </div>
    </article>
    <n-button v-if="sessions.length > 5" text size="small" @click="showAll = !showAll">{{ showAll ? '收起记录' : '查看更多记录' }}</n-button>
    <p class="muted">时长按游戏进程运行时间计算，包含挂机，可在结束后修正。休眠期间不累计；从托盘退出管理器会停止计时。</p>
    <n-modal :show="!!editing" preset="card" title="修正这次游玩记录" style="max-width: 460px" :mask-closable="!busy" :closable="!busy" @update:show="(value: boolean) => { if (!value) editing = null; }">
      <div class="edit-session"><label>本次时长（分钟）<n-input-number v-model:value="editMinutes" :min="0" :max="43200" :precision="0" :disabled="busy" /></label><label>备注<n-input v-model:value="editNote" type="textarea" :maxlength="2000" :disabled="busy" /></label><n-button type="primary" :loading="busy" :disabled="busy || editMinutes === null" @click="saveEdit">保存并更新累计时长</n-button></div>
    </n-modal>
  </section>
</template>

<style scoped>
.journal { padding: 20px; background: var(--gv-surface); border: 1px solid var(--gv-border); border-radius: var(--gv-radius); }
.journal__head { display: flex; align-items: baseline; justify-content: space-between; gap: 12px; margin-bottom: 14px; }
.journal__head h3 { margin: 0; font: 500 var(--gv-fs-title)/1.5 var(--gv-font-display); }
.journal__subhead { margin: 24px 0 10px; }
.journal__subhead h4 { margin: 0 0 4px; font-weight: 500; }
.journal__subhead small, .muted, .note-actions { font-size: var(--gv-fs-label); color: var(--gv-text-faint); line-height: 1.7; }
.note-actions { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin-top: 10px; }
.session { display: flex; justify-content: space-between; align-items: flex-start; gap: 14px; padding: 13px 0; border-top: 1px solid var(--gv-border); }
.session__main { min-width: 0; }
.session__title { display: flex; gap: 14px; flex-wrap: wrap; font-size: var(--gv-fs-label); color: var(--gv-text-dim); }
.session__title strong { font-weight: 500; color: var(--gv-text); }
.session__note { margin: 6px 0 0; color: var(--gv-text-faint); font-size: var(--gv-fs-label); overflow-wrap: anywhere; }
.session__actions { display: flex; flex: none; gap: 12px; }
.live { color: var(--gv-success); font-size: var(--gv-fs-label); }
.interrupted { color: var(--gv-warn); }
.journal__error { color: var(--gv-danger); font-size: var(--gv-fs-label); }
.edit-session { display: flex; flex-direction: column; gap: 18px; }
.edit-session label { display: flex; flex-direction: column; gap: 8px; }
</style>
