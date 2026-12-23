import { reactive } from "vue";
import { api, errorText, onGamesChanged, onPlayChanged, onSavesChanged } from "../lib/api";
import type { ContinueGame } from "../lib/types";

export const playStore = reactive({ games: [] as ContinueGame[], error: "", ready: false, revision: 0 });
let pending: Promise<void> | null = null;

export function refreshPlaying(): Promise<void> {
  if (pending) return pending;
  pending = (async () => {
    try {
      playStore.games = (await api.play.continueGames()) ?? [];
      playStore.error = "";
      playStore.ready = true;
      playStore.revision++;
    } catch (err) { playStore.error = errorText(err); }
    finally { pending = null; }
  })();
  return pending;
}

export function initPlaying(): () => void {
  const refresh = () => { void refreshPlaying(); };
  const dispose = [onGamesChanged(refresh), onPlayChanged(refresh), onSavesChanged(refresh)];
  const timer = window.setInterval(refresh, 10000);
  refresh();
  return () => { window.clearInterval(timer); dispose.forEach((stop) => stop()); };
}
