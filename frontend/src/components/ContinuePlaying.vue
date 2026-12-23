<script setup lang="ts">
import { shallowRef } from "vue";
import { useRouter } from "vue-router";
import { NButton, useMessage } from "naive-ui";
import PosterImage from "./PosterImage.vue";
import { api, errorText } from "../lib/api";
import { timeAgo } from "../lib/format";
import { playStore, refreshPlaying } from "../state/play";

const router = useRouter();
const message = useMessage();
const launching = shallowRef<number | null>(null);
async function launch(id: number) {
  launching.value = id;
  try { await api.games.launch(id); await refreshPlaying(); message.success("游戏已启动，正在自动计时"); }
  catch (err) { message.error(errorText(err)); }
  finally { launching.value = null; }
}
</script>

<template>
  <section v-if="playStore.games.length || playStore.error" class="continue" aria-label="继续游玩">
    <div class="continue__heading">
      <h2>接着上次的故事</h2>
      <span>关闭窗口后，托盘会继续记录</span>
    </div>
    <p v-if="playStore.error" class="continue__error">续玩记录读取失败：{{ playStore.error }}</p>
    <div class="continue__list">
      <article v-for="item in playStore.games" :key="item.game.id" class="bookmark">
        <button class="bookmark__cover" type="button" :aria-label="`查看${item.game.title}`" @click="router.push(`/game/${item.game.id}`)">
          <PosterImage :src="item.game.poster" :title="item.game.title" />
        </button>
        <div class="bookmark__body">
          <div class="bookmark__meta">
            <span v-if="item.session?.status === 'running'" class="bookmark__live">正在游玩 · {{ Math.floor(item.session.seconds / 60) }} 分钟</span>
            <span v-else>{{ item.game.lastPlayedAt ? timeAgo(item.game.lastPlayedAt) + '玩过' : '准备开始' }}</span>
          </div>
          <button class="bookmark__title" type="button" @click="router.push(`/game/${item.game.id}`)">{{ item.game.title }}</button>
          <p class="bookmark__note">{{ item.game.resumeNote || "留一句提醒，下次回来就知道玩到哪里。" }}</p>
          <div class="bookmark__foot">
            <n-button size="small" type="primary" :disabled="item.session?.status === 'running' || launching !== null" :loading="launching === item.game.id" @click="launch(item.game.id)">
              {{ item.session?.status === 'running' ? '计时中' : '启动游戏' }}
            </n-button>
            <n-button size="small" text @click="router.push(`/game/${item.game.id}`)">进度与存档</n-button>
          </div>
          <small v-if="item.session?.backupError" class="continue__error">上次备份失败，点详情查看</small>
          <small v-else class="bookmark__backup">{{ item.lastBackup ? `存档备份：${timeAgo(item.lastBackup.createdAt)}` : '尚无存档备份' }}</small>
        </div>
      </article>
    </div>
  </section>
</template>

<style scoped>
.continue { flex: none; padding-bottom: 22px; border-bottom: 1px solid var(--gv-border); }
.continue__heading { display: flex; align-items: baseline; justify-content: space-between; gap: 12px; margin-bottom: 16px; }
.continue__heading h2 { margin: 0; font: 500 var(--gv-fs-subhead)/1.4 var(--gv-font-display); }
.continue__heading span, .bookmark__meta, .bookmark__backup { color: var(--gv-text-faint); font-size: var(--gv-fs-label); }
.continue__list { display: grid; grid-template-columns: repeat(auto-fit, minmax(270px, 1fr)); gap: 24px; }
.bookmark { display: flex; gap: 16px; min-width: 0; }
.bookmark__cover { width: 88px; flex: none; border: 0; padding: 0; background: transparent; cursor: pointer; align-self: flex-start; }
.bookmark__body { min-width: 0; display: flex; flex-direction: column; align-items: flex-start; gap: 8px; }
.bookmark__title { padding: 0; border: 0; background: none; color: var(--gv-text); font: 500 var(--gv-fs-title)/1.5 var(--gv-font-display); text-align: left; cursor: pointer; }
.bookmark__note { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; color: var(--gv-text-dim); font-size: var(--gv-fs-label); display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.bookmark__foot { display: flex; flex-wrap: wrap; gap: 14px; margin-top: auto; }
.bookmark__live { color: var(--gv-success); }
.continue__error { color: var(--gv-danger); font-size: var(--gv-fs-label); }
@media (max-width: 1100px) { .continue__heading { align-items: flex-start; flex-direction: column; } }
</style>
