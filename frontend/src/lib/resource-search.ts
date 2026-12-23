export type ResourceSource = "touchgal" | "kungal";

export interface ResourceHit {
  id: string;
  name: string;
  subtitle: string;
  image: string;
  rating: number;
  pageUrl: string;
}

export interface ResourceLink {
  url: string;
  storage: string;
  size: string;
  code: string;
  password: string;
  expired: boolean;
  notice?: string;
}

export interface ResourceEntry {
  id: string;
  name: string;
  kind: string;
  kindLabel: string;
  languages: string[];
  languageLabel: string;
  platforms: string[];
  platformLabel: string;
  providers: string[];
  size: string;
  note: string;
  expired: boolean;
  updatedAt: string;
  pageUrl: string;
  links: ResourceLink[];
}

export interface ResourceDownload {
  links: ResourceLink[];
  code: string;
  password: string;
}

const languageNames: Record<string, string> = {
  "zh-cn": "简体中文", "zh-tw": "繁体中文", "ja-jp": "日文", "en-us": "英文", other: "其他语言",
};
const platformNames: Record<string, string> = {
  win: "Windows", and: "Android", mac: "macOS", lin: "Linux", ios: "iOS", web: "网页", dvd: "DVD", other: "其他平台",
};
const kindNames: Record<string, string> = {
  game: "游戏本体", patch: "补丁", collection: "合集", crack_fix: "兼容修复", mod: "MOD", tool: "工具",
  walkthrough: "攻略", ost: "原声音乐", voice: "语音", cg: "CG", wallpaper: "壁纸", artbook: "画集", video: "视频", other: "其他",
};
export const resourceKindOptions = [
  { label: "全部类型", value: "" },
  ...Object.entries(kindNames).map(([value, label]) => ({ value, label })),
];
export function languageLabel(values: string[]): string { return values.map((value) => languageNames[value] ?? value).join(" / "); }
export function platformLabel(values: string[]): string { return values.map((value) => platformNames[value] ?? value).join(" / "); }
export function resourceKindLabel(value: string): string { return kindNames[value] ?? value; }

// Only web links are handed to the browser; magnets and other protocols remain
// copyable without passing them through the app's HTTP-only OpenURL helper.
export function webResourceURL(value: string): boolean {
  try { const url = new URL(value); return ["http:", "https:"].includes(url.protocol) && !!url.hostname && !url.username && !url.password; }
  catch { return false; }
}

// The upstream SearchPage keeps keywords in React state, not URL parameters.
// Open its real route and let the explicit browser action copy the keyword.
export function touchgalSearchURL(site: string): string {
  const base = site.trim() || "https://www.touchgal.pro/";
  if (!webResourceURL(base)) throw new Error("TouchGal 站点地址无效，请在设置中检查");
  return new URL("/search", base).href;
}
export function linkProvider(value: string): string {
  try { return new URL(value).hostname || "下载链接"; } catch { return "下载链接"; }
}
