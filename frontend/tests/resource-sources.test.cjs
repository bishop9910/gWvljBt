const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const ts = require('typescript');
const vue = require('vue');

// Run the actual TypeScript composables with real Vue reactivity. Only the
// desktop RPC boundary and component-unmount hook are replaced for Node tests.
function loadTS(relative, dependencies) {
  const filename = path.join(__dirname, '..', relative);
  const code = ts.transpileModule(fs.readFileSync(filename, 'utf8'), {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText;
  const module = { exports: {} };
  vm.runInThisContext(`(function(require, module, exports) { ${code}\n})`, { filename })(
    (name) => name in dependencies ? dependencies[name] : require(name), module, module.exports,
  );
  return module.exports;
}
function deferred() { let resolve; const promise = new Promise((done) => { resolve = done; }); return { promise, resolve }; }
const work = (id, name = id) => ({ id, name, originalName: '', cover: '', rating: 0, developer: '', releaseDate: '', pageUrl: `https://example.com/${id}` });
const page = (items, total = items.length) => ({ items, total, page: 1, limit: 12 });
const resource = (id) => ({ id, kind: 'game', name: id, languages: ['zh-cn'], platforms: ['win'], providers: [], size: '', note: '', state: 'valid', updatedAt: '', pageUrl: '', links: [] });
const flush = () => new Promise((resolve) => setImmediate(resolve));

function harness(t) {
  const disposers = [];
  const store = vue.reactive({ data: { kungalUrl: 'https://kun.example/', kungalIncludeNsfw: true, touchgalUrl: 'https://touch.example/', touchgalIncludeNsfw: false, touchgalCookie: '', touchgalToken: '' } });
  const calls = [];
  const api = {
    kungal: { search: async (...args) => { calls.push(['kungal', ...args]); return page([]); }, resources: async () => page([]), download: async () => ({ links: [], extractionCode: '', archivePassword: '' }) },
    touchgal: { searchPage: async (...args) => { calls.push(['touchgal', ...args]); return page([]); }, resources: async () => [] },
  };
  const dependencies = {
    vue: { ...vue, onUnmounted: (callback) => disposers.push(callback) },
    '../lib/api': { api, errorText: (err) => err.message || String(err) },
    '../state/config': { configStore: store, patchConfig: async (key, value) => { store.data[key] = value; } },
    '../lib/resource-search': loadTS('src/lib/resource-search.ts', {}),
  };
  const scope = vue.effectScope();
  const finder = scope.run(() => loadTS('src/composables/useResourceFinder.ts', dependencies).useResourceFinder());
  const downloads = loadTS('src/composables/useResourceDownloads.ts', dependencies).useResourceDownloads();
  t.after(() => { scope.stop(); disposers.forEach((dispose) => dispose()); });
  return { finder, downloads, api, store, calls };
}

test('default source and adult-content preferences stay independent', async (t) => {
  const { finder, store } = harness(t);
  assert.equal(finder.source.value, 'kungal');
  assert.equal(finder.includeNSFW.value, true);
  finder.switchSource('touchgal');
  assert.equal(finder.includeNSFW.value, false);
  await finder.changeNSFW(true);
  assert.equal(store.data.touchgalIncludeNsfw, true);
  finder.switchSource('kungal');
  await finder.changeNSFW(false);
  assert.equal(store.data.kungalIncludeNsfw, false);
  assert.equal(store.data.touchgalIncludeNsfw, true);
});

test('reopening the finder prioritizes Kungal and discards the previous TouchGal request', async (t) => {
  const { finder, api, calls } = harness(t);
  finder.switchSource('touchgal');
  const previous = deferred();
  api.touchgal.searchPage = () => previous.promise;
  finder.query.value = 'old title';
  const pending = finder.search();
  await finder.start('CLANNAD');
  assert.equal(finder.source.value, 'kungal');
  assert.equal(finder.query.value, 'CLANNAD');
  assert.deepEqual(calls, [['kungal', 'CLANNAD', 1, true]]);
  previous.resolve(page([{ id: 86, name: 'stale TouchGal result' }]));
  await pending;
  assert.equal(finder.hits.value.length, 0);
  assert.equal(finder.loading.value, false);
});

test('switching back to Kungal after a TouchGal failure keeps the keyword', async (t) => {
  const { finder, api, calls } = harness(t);
  finder.switchSource('touchgal');
  api.touchgal.searchPage = async () => { throw new Error('TouchGal 要求浏览器验证，请使用网页搜索'); };
  finder.query.value = '游戏 & title';
  await finder.search();
  assert.match(finder.error.value, /浏览器验证/);
  assert.equal(finder.query.value, '游戏 & title');
  finder.switchSource('kungal');
  await flush();
  assert.deepEqual(calls, [['kungal', '游戏 & title', 1, true]]);
  assert.equal(finder.error.value, '');
});

test('browser fallback opens the real TouchGal search route on the configured site', () => {
  const { touchgalSearchURL } = loadTS('src/lib/resource-search.ts', {});
  assert.equal(touchgalSearchURL(''), 'https://www.touchgal.pro/search');
  assert.equal(touchgalSearchURL('https://mirror.example/'), 'https://mirror.example/search');
  assert.throws(() => touchgalSearchURL('javascript:alert(1)'));
  assert.throws(() => touchgalSearchURL('https://user:password@example.com'));
});

test('a late search from the previous source cannot overwrite TouchGal results', async (t) => {
  const { finder, api } = harness(t);
  const old = deferred();
  api.kungal.search = () => old.promise;
  api.touchgal.searchPage = async () => page([{ id: 86, name: 'Touch result', banner: '', rating: 0, pageUrl: '', language: '', platform: '' }], 27);
  finder.query.value = 'CLANNAD';
  const previous = finder.search();
  finder.switchSource('touchgal');
  await flush();
  old.resolve(page([work('old', 'Wrong source')]));
  await previous;
  assert.equal(finder.hits.value[0].name, 'Touch result');
  assert.equal(finder.searchTotal.value, 27);
  assert.equal(finder.loading.value, false);
});

test('TouchGal pagination keeps the real total and selected page', async (t) => {
  const { finder, api } = harness(t);
  finder.switchSource('touchgal');
  const pages = [];
  api.touchgal.searchPage = async (_query, number) => { pages.push(number); return page([], 41); };
  finder.query.value = 'title';
  await finder.search(); await finder.search(2);
  assert.deepEqual(pages, [1, 2]);
  assert.equal(finder.searchPage.value, 2);
  assert.equal(finder.searchTotal.value, 41);
});

test('a late resource response cannot replace the newer selected work', async (t) => {
  const { finder, api } = harness(t);
  const old = deferred();
  api.kungal.resources = (id) => id === 'first' ? old.promise : Promise.resolve(page([resource('new-resource')]));
  const pending = finder.loadResources('first');
  await finder.loadResources('second');
  old.resolve(page([resource('old-resource')])); await pending;
  assert.equal(finder.activeId.value, 'second');
  assert.equal(finder.resources.value[0].id, 'new-resource');
});

test('TouchGal managed links keep their notice and original resource URL', async (t) => {
  const { finder, api } = harness(t);
  finder.switchSource('touchgal');
  api.touchgal.resources = async () => [{ id: 7, name: 'managed', type: '', section: '', language: '', platform: '', note: '', createdAt: '', pageUrl: 'https://touch.example/game/resource/7', links: [{ url: '', storage: 's3', size: '', code: '', password: '', notice: '到原帖获取' }] }];
  await finder.loadResources('86');
  assert.equal(finder.resources.value[0].pageUrl, 'https://touch.example/game/resource/7');
  assert.equal(finder.resources.value[0].links[0].url, '');
  assert.equal(finder.resources.value[0].links[0].notice, '到原帖获取');
});

test('changing provider origin invalidates an in-flight browse response', async (t) => {
  const { finder, api, store } = harness(t);
  const old = deferred(); api.kungal.search = () => old.promise;
  finder.query.value = 'title'; const pending = finder.search();
  store.data.kungalUrl = 'https://other.example/';
  old.resolve(page([work('wrong-origin')])); await pending;
  assert.equal(finder.hits.value.length, 0);
  assert.equal(finder.searched.value, false);
});

test('download issuance waits for explicit action, deduplicates, and resets on close', async (t) => {
  const { downloads, api } = harness(t);
  let calls = 0; const pending = deferred();
  api.kungal.download = () => { calls++; return pending.promise; };
  assert.equal(calls, 0);
  const request = downloads.fetch('7'); await downloads.fetch('7');
  assert.equal(calls, 1);
  pending.resolve({ links: [{ url: 'https://share.example/file', expired: false }], extractionCode: 'test-code', archivePassword: '' });
  await request; await downloads.fetch('7');
  assert.equal(calls, 1);
  assert.equal(downloads.downloads['7'].code, 'test-code');
  downloads.reset();
  assert.equal(downloads.downloads['7'], undefined);
});
