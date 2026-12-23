import { reactive } from "vue";
import { api, errorText } from "../lib/api";
import { linkProvider, type ResourceDownload } from "../lib/resource-search";

// One panel session shares its results across resource selections and source
// switches. Closing the panel drops the secrets and invalidates pending replies.
export function useResourceDownloads() {
  const downloads = reactive<Record<string, ResourceDownload>>({});
  const pending = reactive<Record<string, boolean>>({});
  const errors = reactive<Record<string, string>>({});
  let epoch = 0;
  function reset() {
    epoch++;
    for (const record of [downloads, pending, errors]) for (const key of Object.keys(record)) delete record[key];
  }
  async function fetch(id: string) {
    if (pending[id] || downloads[id]) return;
    const current = epoch; pending[id] = true; delete errors[id];
    try {
      const response = await api.kungal.download(id);
      if (current !== epoch) return;
      downloads[id] = {
        links: (response.links ?? []).map((item) => ({ url: item.url, expired: item.expired, storage: linkProvider(item.url), size: "", code: "", password: "" })),
        code: response.extractionCode, password: response.archivePassword,
      };
    } catch (err) { if (current === epoch) errors[id] = errorText(err); }
    finally { if (current === epoch) pending[id] = false; }
  }
  return { downloads, pending, errors, fetch, reset };
}
