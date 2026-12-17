// 仕様: docs/spec/web-ui-migration.md#画面と操作、docs/spec/gallery.md、docs/spec/session-grouping.md
import { api, imageURL, type State, type Item, type Group, type Settings } from './api.js';
import { icon } from './icons.js';

const el = <T extends HTMLElement = HTMLElement>(id: string): T => document.getElementById(id) as T;
const escape = (s: string): string => s.replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]!);
const button = (id: string, label: string, glyph: string, cls = ''): string => `<button id="${id}" class="${cls}" type="button" aria-label="${escape(label)}">${icon(glyph)}<span>${label}</span></button>`;
const groupName = (g: Group): string => g.Session.ID === 0 ? '未分類' : g.Session.Name || `セッション ${g.Session.ID}`;
let state: State = { devices: [], groups: [], logs: [], busy: '', running: false, closing: false, version: '', release: null };
let selected = new Set<string>();
let pending = false, loading = false, dirty = false, closing = false, updateDismissed = false;
let galleryKey = '', deviceKey = '', previewFile = '', dragSource = '';
let refreshTimer: ReturnType<typeof setTimeout> | undefined;
let renameTarget: { file?: string; session?: number } = {};
let lastFocus: HTMLElement | null = null;
const visible = (): Item[] => state.groups.flatMap(g => g.Items);
const filter = (): string => el<HTMLSelectElement>('filter').value;
const newest = (): boolean => el<HTMLSelectElement>('sort').value === 'new';
const settings = (): Settings => ({
  mode: el<HTMLSelectElement>('mode').value, prefix: el<HTMLInputElement>('prefix').value,
  interval: Number(el<HTMLInputElement>('interval').value), settling: Number(el<HTMLInputElement>('settling').value), frames: Number(el<HTMLInputElement>('frames').value),
});

el('app').innerHTML = `
  <main class="workspace">
    <header class="fixed-area">
      <div id="update" class="update" hidden></div>
      <div class="titlebar">
        <div class="brand"><img src="/icon.png" alt="" width="36" height="36"><div><h1>OmniShot</h1><p>撮影から整理まで、ひとつの場所で。</p></div></div>
        <nav aria-label="アプリの操作">${button('diagnose', '接続確認', 'cable')}${button('help', '使い方', 'help')}${button('quit', '終了', 'quit', 'quiet')}</nav>
      </div>
      <section class="capture-panel" aria-label="撮影設定と端末操作">
        <form id="settings" class="settings" novalidate>
          <label>チェック間隔 <span class="input-unit"><input id="interval" type="number" min="0.1" max="30" step="0.1" value="0.3" required><span>秒</span></span></label>
          <label id="settling-field">静止待ち時間 <span class="input-unit"><input id="settling" type="number" min="0.1" max="30" step="0.1" value="1" required><span>秒</span></span></label>
          <label id="frames-field" hidden>判定回数 <span class="input-unit"><input id="frames" type="number" min="1" max="10" step="1" value="3" required><span>回</span></span></label>
          <label>撮影モード<select id="mode" aria-describedby="mode-help"><option>静的</option><option>動的</option></select></label>
          <label>ファイル名の接頭辞 <span class="optional">任意</span><input id="prefix" type="text" placeholder="例：ログイン手順" autocomplete="off"></label>
        </form>
        <!-- 仕様: docs/spec/web-ui-migration.md#画面と操作（モードの説明と操作できない理由） -->
        <p id="mode-help" class="control-hint">静的：画面の変化を検知してから、指定した待ち時間の後に撮影します。</p>
        <p id="settings-error" class="field-error" role="alert" hidden></p>
        <div class="capture-actions">
          <label class="device-field">撮影する端末<select id="device" aria-label="撮影する端末"><option value="">端末を確認中…</option></select></label>
          ${button('refresh', '更新', 'refresh')}
          <!-- 仕様: docs/spec/web-ui-migration.md#画面と操作（状態と撮影操作をこの順で右寄せ） -->
          <div class="shutter-actions"><span id="status" role="status" class="status">準備中…</span>${button('manual', '手動撮影', 'camera', 'info')}${button('start', '自動撮影', 'play', 'primary')}${button('stop', '停止', 'stop', 'danger-outline')}</div>
        </div>
        <p id="capture-hint" class="control-hint">端末の接続を確認しています。</p>
      </section>
      <div id="error" class="error" role="alert" hidden><span></span>${button('dismiss-error', '閉じる', 'close', 'icon-only')}</div>
      <section class="library-bar" aria-label="画像の整理">
        <div class="library-heading"><h2>ギャラリー</h2><span id="count">0枚</span></div>
        <div class="selection-actions">${button('select-all', '全選択', 'check')}${button('clear', '選択解除', 'close', 'quiet')}${button('export', 'ZIP保存', 'download', 'info')}${button('delete', '削除', 'trash', 'danger-quiet')}</div>
        <div class="view-options"><select id="filter" aria-label="OSで絞り込み"><option>すべて</option><option>iOS</option><option>Android</option></select><select id="sort" aria-label="表示順"><option value="new">新しい順</option><option value="old">古い順</option></select></div>
      </section>
      <details class="console" id="console"><summary>${icon('log')}<span>ログ</span><span id="log-last"></span></summary><pre id="logs" tabindex="0" aria-label="撮影ログ"></pre></details>
      <p id="selection-hint" class="gallery-hint">画像のチェックを付けると、ZIP保存・削除ができます。</p>
    </header>
    <section id="gallery" class="gallery" tabindex="-1" aria-label="撮影した画像">
      <div id="empty" class="empty">${icon('image')}<h2>撮影した画像がここに並びます</h2><p>端末をUSBで接続し、手動撮影または自動撮影を始めてください。</p><button id="empty-setup" type="button">${icon('cable')}接続を確認する</button></div>
      <div id="groups"></div>
    </section>
    <footer class="workspace-footer"><span>画像は終了時に削除されます。必要な画像は保存してください。</span><span id="version"></span></footer>
  </main>
  <dialog id="preview" class="preview-dialog" aria-labelledby="preview-title"><div class="dialog-header"><h2 id="preview-title"></h2>${button('preview-close', '閉じる', 'close')}</div><div class="preview-body"><button id="previous" class="icon-only" aria-label="前の画像">${icon('left')}</button><img id="preview-image" alt=""><button id="next" class="icon-only" aria-label="次の画像">${icon('right')}</button><aside><h3>撮影情報</h3><dl id="metadata"></dl>${button('save-png', 'PNG保存', 'download', 'info')}${button('delete-png', '画像を削除', 'trash', 'danger-quiet')}</aside></div><p id="preview-position" class="preview-position"></p></dialog>
  <dialog id="guide" class="guide-dialog" aria-labelledby="guide-title"><div class="dialog-header"><h2 id="guide-title">使い方</h2>${button('guide-close', '閉じる', 'close')}</div><nav id="guide-tabs" class="tabs" aria-label="使い方の項目"></nav><div id="guide-content" class="guide-content"></div></dialog>
  <dialog id="rename" class="rename-dialog" aria-labelledby="rename-title"><form id="rename-form"><h2 id="rename-title">名前を変更</h2><label>表示名<input id="rename-input" type="text" autocomplete="off"></label><div class="dialog-actions">${button('rename-cancel', 'キャンセル', 'close')}<button type="submit" class="primary">${icon('check')}変更する</button></div></form></dialog>
  <div id="closing" class="closing" role="status" hidden><div>${icon('stop')}<h2>OmniShotを終了しています</h2><p>撮影を停止し、接続と一時データを片付けています。</p></div></div>`;

// 仕様: docs/spec/manual-capture.md#実現内容（OSに合わせてショートカットを表示する）
const macShortcut = /Mac/.test(navigator.platform);
const manualShortcut = macShortcut ? '⌘Enter' : 'Ctrl＋Enter';
const manualButton = el<HTMLButtonElement>('manual');
manualButton.insertAdjacentHTML('beforeend', '<kbd aria-hidden="true">Space</kbd>');
manualButton.setAttribute('aria-keyshortcuts', macShortcut ? 'Space Meta+Enter' : 'Space Control+Enter');
manualButton.setAttribute('aria-label', `手動撮影（Space または ${manualShortcut}）`);
manualButton.title = `手動撮影：Space（ギャラリー・余白にフォーカス中）または ${manualShortcut}`;

function showError(error: unknown): void {
  if (closing) return;
  const message = String(error instanceof Error ? error.message : error);
  el('error').querySelector('span')!.textContent = message;
  el('error').hidden = false;
  const dialog = document.querySelector<HTMLDialogElement>('dialog[open]');
  if (dialog) {
    let feedback = dialog.querySelector<HTMLElement>('.dialog-error');
    if (!feedback) { feedback = document.createElement('p'); feedback.className = 'dialog-error'; feedback.setAttribute('role', 'alert'); dialog.prepend(feedback); }
    feedback.textContent = message;
  }
}
async function run(action: () => Promise<unknown>): Promise<void> {
  if (pending || closing) return;
  pending = true; renderControls();
  try { await action(); } catch (error) { showError(error); }
  finally { pending = false; await reload(); renderControls(); }
}
async function reload(): Promise<void> {
  if (closing) return;
  if (loading) { dirty = true; return; }
  loading = true;
  try { state = await api().GetState(filter(), newest()); render(); }
  catch (error) { showError(error); }
  finally { loading = false; if (dirty) { dirty = false; void reload(); } }
}
function queueReload(): void {
  if (refreshTimer) return;
  refreshTimer = setTimeout(() => { refreshTimer = undefined; void reload(); }, 60);
}
function validate(): boolean {
  const s = settings();
  const invalid = !Number.isFinite(s.interval) || s.interval < .1 || s.interval > 30 || (s.mode === '静的' ? !Number.isFinite(s.settling) || s.settling < .1 || s.settling > 30 : !Number.isInteger(s.frames) || s.frames < 1 || s.frames > 10);
  el('settings-error').hidden = !invalid;
  el('settings-error').textContent = invalid ? '秒数は0.1〜30、判定回数は1〜10の整数で入力してください。' : '';
  return !invalid;
}
// 仕様: docs/spec/web-ui-migration.md#画面と操作（選択中のモードと操作の制限を案内する）
function renderControls(): void {
  const blocked = pending || !!state.busy || closing;
  const noDevice = !el<HTMLSelectElement>('device').value;
  const valid = validate();
  const disable = (id: string, value: boolean): void => { (el(id) as HTMLButtonElement).disabled = value; };
  disable('device', blocked || state.running); disable('refresh', blocked || state.running);
  for (const id of ['diagnose', 'empty-setup', 'filter', 'sort']) disable(id, blocked);
  for (const control of el('groups').querySelectorAll<HTMLButtonElement | HTMLInputElement>('button, input')) control.disabled = blocked;
  disable('manual', blocked || noDevice || !valid); disable('start', blocked || noDevice || state.running || !valid);
  disable('stop', blocked || !state.running);
  const hasSelection = selected.size > 0;
  for (const id of ['export', 'delete', 'clear']) disable(id, blocked || !hasSelection);
  disable('select-all', blocked || visible().length === 0);
  disable('save-png', blocked); disable('delete-png', blocked);
  el('status').textContent = state.busy || (state.running ? '撮影中' : '停止中');
  el('status').classList.toggle('active', state.running || !!state.busy);
  el('count').textContent = `${visible().length}枚${hasSelection ? ` / 選択 ${selected.size}枚` : ''}`;
  el('mode-help').textContent = settings().mode === '静的'
    ? '静的：画面の変化を検知してから、指定した待ち時間の後に撮影します。'
    : '動的：新しい画像で静止を指定回数確認して撮影します。';
  el('capture-hint').textContent = blocked
    ? closing ? '終了処理中です。完了までお待ちください。' : state.busy ? `${state.busy} 完了までお待ちください。` : '処理中です。完了までお待ちください。'
    : noDevice ? state.devices.length ? '撮影する端末を選択してください。' : '端末をUSB接続し、ロックを解除して「更新」を押してください。'
    : !valid ? '設定欄のエラーを修正すると撮影できます。'
    : state.running ? '自動撮影中も手動撮影できます。端末の変更・更新は停止後にできます。'
    : '手動撮影か自動撮影を選べます。停止ボタンは自動撮影中に使えます。';
  el('selection-hint').textContent = blocked
    ? '処理の完了後に、画像の選択・ZIP保存・削除ができます。'
    : hasSelection ? '画像をクリックして拡大。名前をクリックして編集できます。'
    : '画像のチェックを付けると、ZIP保存・削除ができます。';
}

// 仕様: docs/spec/web-ui-migration.md#画面と操作（読み上げで案内と操作を関連付ける）
for (const id of ['device', 'refresh', 'manual', 'start', 'stop']) el(id).setAttribute('aria-describedby', 'capture-hint');
for (const id of ['export', 'delete', 'clear']) el(id).setAttribute('aria-describedby', 'selection-hint');
function render(): void {
  if (state.closing) { beginClosing(); return; }
  const nextDeviceKey = JSON.stringify(state.devices);
  if (deviceKey !== nextDeviceKey) {
    deviceKey = nextDeviceKey;
    const select = el<HTMLSelectElement>('device'), previous = select.value;
    select.replaceChildren(new Option(state.devices.length ? '撮影する端末を選択' : '端末が見つかりません', ''));
    for (const os of ['iOS', 'Android']) {
      const devices = state.devices.filter(d => d.OS === os);
      const parent = state.devices.length > 1 ? document.createElement('optgroup') : select;
      if (parent instanceof HTMLOptGroupElement) { parent.label = os; if (devices.length) select.append(parent); }
      for (const d of devices) parent.append(new Option(`${d.Name || '端末名未取得'} · ${d.OS} · ${d.ID.slice(-6)}`, d.ID));
    }
    select.value = state.devices.some(d => d.ID === previous) ? previous : state.devices.length === 1 ? state.devices[0]!.ID : '';
  }
  renderLogs();
  el('log-last').textContent = state.logs.at(-1) ?? '撮影や接続の履歴を表示';
  el('version').textContent = state.version === 'dev' ? '' : state.version;
  if (state.release && !updateDismissed) {
    el('update').hidden = false;
    el('update').innerHTML = `<span>新しい版 ${escape(state.release.tag_name)} があります（現在 ${escape(state.version)}）</span><button id="open-release">ダウンロードページ</button><button id="dismiss-update" aria-label="更新通知を閉じる">${icon('close')}</button>`;
    el('open-release').onclick = () => { void api().OpenRelease(); };
    el('dismiss-update').onclick = () => { updateDismissed = true; el('update').hidden = true; };
  }
  const key = JSON.stringify(state.groups);
  if (galleryKey !== key) { galleryKey = key; renderGallery(); }
  renderControls(); updateSelection(); refreshPreview();
}

// 仕様: docs/spec/web-ui-migration.md#画面と操作
function renderLogs(): void {
  const logs = el('logs'), text = state.logs.join('\n');
  if (logs.textContent === text) return;
  const follow = !el<HTMLDetailsElement>('console').open || logs.scrollHeight - logs.clientHeight - logs.scrollTop <= 2;
  const previousTop = logs.scrollTop;
  logs.textContent = text;
  logs.scrollTop = follow ? logs.scrollHeight : previousTop;
}

// 仕様: docs/spec/web-ui-migration.md#画面と操作
// 一覧の再描画後も、同じ画像・セッションの操作へ戻せるようにする。
function currentFocusTarget(previous: HTMLElement | null): HTMLElement | null {
  if (!previous || previous.isConnected) return previous;
  const file = previous.closest<HTMLElement>('.card')?.dataset.file;
  const session = previous.closest<HTMLElement>('.session')?.dataset.session;
  if (!session) return el('gallery');
  return [...el('groups').querySelectorAll<HTMLElement>('button, input')].find(node =>
    node.closest<HTMLElement>('.session')?.dataset.session === session &&
    node.closest<HTMLElement>('.card')?.dataset.file === file &&
    node.dataset.action === previous.dataset.action && node.tagName === previous.tagName &&
    node.classList.contains('grip') === previous.classList.contains('grip')
  ) ?? el('gallery');
}

// Only nearby thumbnails retain an image source, bounding decoded image memory.
const observer = new IntersectionObserver(entries => {
  for (const entry of entries) {
    const img = entry.target as HTMLImageElement;
    if (entry.isIntersecting) { if (!img.hasAttribute('src')) img.src = imageURL(img.dataset.file!); }
    else img.removeAttribute('src');
  }
}, { root: el('gallery'), rootMargin: '400px' });

function renderGallery(): void {
  const active = document.activeElement instanceof HTMLElement && el('groups').contains(document.activeElement) ? document.activeElement : null;
  const scroll = el('gallery'), top = scroll.getBoundingClientRect().top;
  const anchor = [...el('groups').querySelectorAll<HTMLElement>('.card')].find(card => card.getBoundingClientRect().bottom > top);
  const anchorFile = anchor?.dataset.file, offset = anchor ? anchor.getBoundingClientRect().top - top : 0;
  const previousScroll = scroll.scrollTop;
  observer.disconnect();
  el('empty').hidden = visible().length > 0;
  el('empty').querySelector('h2')!.textContent = filter() === 'すべて' ? '撮影した画像がここに並びます' : `${filter()}の画像はありません`;
  el('empty').querySelector('p')!.textContent = filter() === 'すべて' ? '端末をUSBで接続し、手動撮影または自動撮影を始めてください。' : '絞り込みを「すべて」にすると、ほかの画像を表示できます。';
  el('groups').innerHTML = state.groups.map(g => `
    <section class="session" data-session="${g.Session.ID}">
      <header class="session-header"><div><button class="session-name" data-action="rename-session" ${g.Session.ID === 0 ? 'disabled' : ''}>${escape(groupName(g))}${g.Session.ID ? icon('edit') : ''}</button><span>${g.Items.length}枚${g.Session.ID ? ` · ${escape(new Date(g.Session.Started).toLocaleTimeString('ja-JP', { hour: '2-digit', minute: '2-digit' }))}` : ''}</span></div>
      <div class="session-actions"><button data-action="select-session">${icon('check')}<span>全選択</span></button><button data-action="export-session">${icon('download')}ZIP保存</button><button data-action="delete-session" class="danger-quiet">${icon('trash')}削除</button></div></header>
      <div class="cards">${g.Items.map(item => `<article class="card" data-file="${escape(item.File)}">
        <div class="card-image"><button data-action="preview" class="open-image" aria-label="${escape(item.Name || item.File)}を拡大"><img data-file="${escape(item.File)}" alt="${escape(item.Name || item.File)}" decoding="async"></button><label class="card-checkbox"><input type="checkbox" aria-label="${escape(item.Name || item.File)}を選択"></label>${item.Meta.manual ? '<span class="manual-badge">手動</span>' : ''}</div>
        <div class="card-footer"><button data-action="rename" class="image-name" title="${escape(item.Name || item.File)} — クリックして編集">${escape(item.Name || item.File)}</button>${item.Session ? `<button class="grip" draggable="true" aria-label="ドラッグして並べ替え" title="ドラッグして並べ替え">${icon('grip')}</button>` : ''}</div>
      </article>`).join('')}</div>
    </section>`).join('');
  lastFocus = currentFocusTarget(lastFocus);
  currentFocusTarget(active)?.focus({ preventScroll: true });
  for (const img of el('groups').querySelectorAll<HTMLImageElement>('img')) observer.observe(img);
  const replacement = anchorFile ? [...el('groups').querySelectorAll<HTMLElement>('.card')].find(card => card.dataset.file === anchorFile) : undefined;
  if (replacement && previousScroll > 0) scroll.scrollTop += replacement.getBoundingClientRect().top - top - offset;
  else scroll.scrollTop = previousScroll;
}
function updateSelection(): void {
  for (const card of el('groups').querySelectorAll<HTMLElement>('.card')) {
    const checked = selected.has(card.dataset.file!);
    card.classList.toggle('selected', checked); card.querySelector<HTMLInputElement>('input')!.checked = checked;
  }
  for (const session of el('groups').querySelectorAll<HTMLElement>('.session')) {
    const group = state.groups.find(g => g.Session.ID === Number(session.dataset.session));
    session.querySelector('[data-action="select-session"] span')!.textContent = group?.Items.every(i => selected.has(i.File)) ? '選択解除' : '全選択';
  }
}

function showDialog(id: string): void {
  lastFocus = document.activeElement as HTMLElement;
  el(id).querySelector('.dialog-error')?.remove();
  el<HTMLDialogElement>(id).showModal();
}
function closeDialog(id: string): void { el<HTMLDialogElement>(id).close(); }
for (const id of ['preview', 'guide', 'rename']) el(id).addEventListener('close', () => {
  if (id === 'preview') { previewFile = ''; el<HTMLImageElement>('preview-image').removeAttribute('src'); }
  if (!closing) currentFocusTarget(lastFocus)?.focus({ preventScroll: true });
});
function openPreview(file: string): void { previewFile = file; refreshPreview(); showDialog('preview'); }
function refreshPreview(): void {
  if (!previewFile) return;
  const items = visible(), index = items.findIndex(i => i.File === previewFile), item = items[index];
  if (!item) { closeDialog('preview'); return; }
  const img = el<HTMLImageElement>('preview-image'), url = imageURL(item.File, true);
  if (img.getAttribute('src') !== url) img.src = url;
  img.alt = item.Name || item.File; el('preview-title').textContent = img.alt;
  el<HTMLButtonElement>('previous').disabled = index <= 0;
  el<HTMLButtonElement>('next').disabled = index >= items.length - 1;
  el('preview-position').textContent = `${index + 1} / ${items.length}`;
  const m = item.Meta;
  el('metadata').innerHTML = (m.capturedAt ? [['撮影日時', m.capturedAt], ['端末', m.deviceName || '不明'], ['OS', `${m.os} ${m.osVersion || '不明'}`], ['解像度', `${m.width} × ${m.height}`], ['撮影方法', m.manual ? '手動' : '自動']] : []).map(([key, value]) => `<dt>${escape(key!)}</dt><dd>${escape(value!)}</dd>`).join('');
}
function navigatePreview(offset: number): void {
  const items = visible(), next = items[items.findIndex(i => i.File === previewFile) + offset];
  if (next) { previewFile = next.File; refreshPreview(); }
}
function openRename(file?: string, session?: number): void {
  renameTarget = { file, session };
  const input = el<HTMLInputElement>('rename-input');
  input.maxLength = session !== undefined ? 50 : 200;
  input.value = file ? visible().find(i => i.File === file)?.Name || '' : state.groups.find(g => g.Session.ID === session)?.Session.Name || '';
  showDialog('rename'); input.focus(); input.select();
}

const guideTabs = ['使い方', 'iPhoneの準備', 'Androidの準備', '困ったとき'];
async function help(index = 0): Promise<void> {
  el('guide-title').textContent = '使い方';
  el('guide-tabs').innerHTML = guideTabs.map((name, n) => `<button class="${n === index ? 'active' : ''}" data-tab="${n}" aria-pressed="${n === index}">${name}</button>`).join('');
  el('guide-tabs').hidden = false;
  const response = await fetch(`/help/${['usage', 'ios', 'android', 'trouble'][index]}.md`);
  if (!response.ok) throw new Error('使い方を読み込めませんでした');
  const markdown = await response.text();
  // Source documents are local; all text is escaped before basic Markdown presentation.
  el('guide-content').innerHTML = markdown.replace(/<!--[\s\S]*?-->/g, '').split('\n').map(line => {
    if (/^#{1,3} /.test(line)) return `<h3>${escape(line.replace(/^#+ /, ''))}</h3>`;
    if (/^- /.test(line)) return `<p class="help-point">${escape(line.slice(2))}</p>`;
    return line.trim() ? `<p>${escape(line)}</p>` : '';
  }).join('');
  if (!el<HTMLDialogElement>('guide').open) showDialog('guide');
}
async function diagnose(): Promise<void> {
  el('guide-title').textContent = '接続確認'; el('guide-tabs').hidden = true;
  el('guide-content').textContent = 'USB端末の接続状態を確認しています…';
  if (!el<HTMLDialogElement>('guide').open) showDialog('guide');
  const results = await api().Diagnose();
  el('guide-content').innerHTML = `<div class="diagnostics">${['iOS', 'Android'].map(os => `<section><h3>${os === 'iOS' ? 'iPhone' : 'Android'}</h3>${results.filter(r => r.Device.OS === os).map(r => `<article><h4>${escape(r.Device.Name || (r.Device.ID ? r.Device.ID.slice(-6) : '未接続'))}</h4><p>${escape(r.Message)}</p>${r.Action ? `<button data-setup="${escape(r.Device.ID)}">${escape(r.Action)}</button>` : ''}</article>`).join('') || '<p>USBで端末を接続してください。</p>'}</section>`).join('')}</div><button id="diagnose-again">${icon('refresh')}状態を更新</button>`;
  el('diagnose-again').onclick = () => { void run(diagnose); };
}

el('groups').addEventListener('change', event => {
  const target = event.target as HTMLInputElement, file = target.closest<HTMLElement>('[data-file]')?.dataset.file;
  if (!file) return; if (target.checked) selected.add(file); else selected.delete(file);
  updateSelection(); renderControls();
});
el('groups').addEventListener('click', event => {
  const target = (event.target as HTMLElement).closest<HTMLButtonElement>('button[data-action]');
  if (!target || pending || state.busy) return;
  const file = target.closest<HTMLElement>('.card')?.dataset.file;
  const group = state.groups.find(g => g.Session.ID === Number(target.closest<HTMLElement>('.session')?.dataset.session));
  switch (target.dataset.action) {
    case 'preview': if (file) openPreview(file); break;
    case 'rename': openRename(file); break;
    case 'rename-session': if (group?.Session.ID) openRename(undefined, group.Session.ID); break;
    case 'select-session': if (group) { const all = group.Items.every(i => selected.has(i.File)); for (const i of group.Items) { if (all) selected.delete(i.File); else selected.add(i.File); } updateSelection(); renderControls(); } break;
    case 'export-session': if (group) void run(() => api().Export(group.Items.map(i => i.File), group.Session.ID, false)); break;
    case 'delete-session': if (group) void deleteFiles(group.Items.map(i => i.File)); break;
  }
});
el('groups').addEventListener('dragstart', event => {
  const target = event.target as HTMLElement;
  if (!target.closest('.grip') || pending || state.busy) { event.preventDefault(); return; }
  dragSource = target.closest<HTMLElement>('.card')?.dataset.file || '';
  event.dataTransfer?.setData('text/plain', dragSource);
});
el('groups').addEventListener('dragover', event => {
  const card = (event.target as HTMLElement).closest<HTMLElement>('.card');
  const source = visible().find(i => i.File === dragSource), target = visible().find(i => i.File === card?.dataset.file);
  if (source?.Session && source.Session === target?.Session) { event.preventDefault(); card?.classList.add('drop-target'); }
});
el('groups').addEventListener('dragleave', event => { (event.target as HTMLElement).closest('.card')?.classList.remove('drop-target'); });
el('groups').addEventListener('dragend', () => { dragSource = ''; for (const card of document.querySelectorAll('.drop-target')) card.classList.remove('drop-target'); });
el('groups').addEventListener('drop', event => {
  event.preventDefault(); const target = (event.target as HTMLElement).closest<HTMLElement>('.card')?.dataset.file;
  const source = dragSource; dragSource = '';
  if (source && target && source !== target) void run(() => api().Move(source, target, newest()));
});

async function deleteFiles(files: string[]): Promise<void> {
  const before = visible(), index = before.findIndex(i => i.File === previewFile);
  await run(async () => {
    await api().Delete(files);
    const nextState = await api().GetState(filter(), newest());
    const remaining = new Set(nextState.groups.flatMap(g => g.Items.map(i => i.File)));
    selected = new Set([...selected].filter(file => !files.includes(file) || remaining.has(file)));
    if (previewFile && !remaining.has(previewFile)) {
      const next = before.slice(index + 1).find(i => remaining.has(i.File)) || [...before.slice(0, index)].reverse().find(i => remaining.has(i.File));
      if (next) previewFile = next.File; else closeDialog('preview');
    }
  });
}

el('settings').addEventListener('submit', event => event.preventDefault());
el('settings').addEventListener('input', () => {
  const dynamic = settings().mode === '動的';
  el('settling-field').hidden = dynamic; el('frames-field').hidden = !dynamic;
  renderControls();
  if (validate()) void api().Configure(settings()).catch(showError);
});
el('refresh').onclick = () => { void run(() => api().RefreshDevices()); };
el('device').onchange = renderControls;
el('manual').onclick = () => { void run(() => api().Capture('manual', el<HTMLSelectElement>('device').value, settings())); };
// 仕様: docs/spec/manual-capture.md#受入基準（編集・処理・キーリピート中は撮影しない）
document.addEventListener('keydown', event => {
  if (event.defaultPrevented || event.isComposing || event.repeat || event.altKey || event.shiftKey) return;
  const space = event.key === ' ';
  if (space) {
    if (event.metaKey || event.ctrlKey) return;
  } else if (event.key !== 'Enter' || (macShortcut ? !event.metaKey || event.ctrlKey : !event.ctrlKey || event.metaKey)) return;
  const target = event.target;
  if (target instanceof Element && (target.closest('input, textarea, select') || target instanceof HTMLElement && target.isContentEditable)) return;
  // 仕様: docs/spec/manual-capture.md#受入基準（スペースは標準のボタン・リンク操作を優先する）
  if (space) {
    if (!(target instanceof Element)) return;
    if (target.closest('button, a[href], summary, [role="button"], [role="link"], [role="checkbox"], [role="switch"], [role="slider"], [role="menuitem"], [role="tab"]')) return;
    if (target !== document.body && !target.matches('.workspace') && !target.closest('#gallery')) return;
  }
  if (document.querySelector('dialog[open]') || pending || state.busy || closing || manualButton.disabled) return;
  event.preventDefault();
  manualButton.click();
});
el('start').onclick = () => { void run(() => api().Capture('auto', el<HTMLSelectElement>('device').value, settings())); };
el('stop').onclick = () => { void run(() => api().Stop()); };
el('quit').onclick = () => { void api().Quit(); };
el('diagnose').onclick = el('empty-setup').onclick = () => { void run(diagnose); };
el('help').onclick = () => { void help().catch(showError); };
el('guide-tabs').onclick = event => { const tab = (event.target as HTMLElement).closest<HTMLElement>('[data-tab]'); if (tab) void help(Number(tab.dataset.tab)).catch(showError); };
el('guide-content').onclick = event => {
  const button = (event.target as HTMLElement).closest<HTMLElement>('[data-setup]');
  if (button) void run(async () => { const result = await api().SetupAction(button.dataset.setup!); await diagnose(); if (result) { const p = document.createElement('p'); p.textContent = result; el('guide-content').append(p); } });
};
el('guide-close').onclick = () => closeDialog('guide');
el('preview-close').onclick = () => closeDialog('preview');
el('previous').onclick = () => navigatePreview(-1); el('next').onclick = () => navigatePreview(1);
el('preview').addEventListener('keydown', event => { if (event.key === 'ArrowLeft') navigatePreview(-1); if (event.key === 'ArrowRight') navigatePreview(1); });
el('save-png').onclick = () => { void run(() => api().Export([previewFile], -1, true)); };
el('delete-png').onclick = () => { void deleteFiles([previewFile]); };
el('rename-cancel').onclick = () => closeDialog('rename');
el('rename-form').onsubmit = event => {
  event.preventDefault(); const value = el<HTMLInputElement>('rename-input').value;
  void run(async () => { if (renameTarget.file) await api().Rename(renameTarget.file, value); else await api().RenameSession(renameTarget.session!, value); closeDialog('rename'); });
};
el('select-all').onclick = () => { for (const item of visible()) selected.add(item.File); updateSelection(); renderControls(); };
el('clear').onclick = () => { selected.clear(); updateSelection(); renderControls(); };
el('export').onclick = () => { void run(() => api().Export([...selected], -1, false)); };
el('delete').onclick = () => { void deleteFiles([...selected]); };
el('filter').onchange = () => { void reload(); };
el('sort').onchange = () => { void run(() => api().ResetOrder()); };
el('dismiss-error').onclick = () => { el('error').hidden = true; };
function beginClosing(): void {
  closing = true; observer.disconnect();
  for (const dialog of document.querySelectorAll<HTMLDialogElement>('dialog[open]')) dialog.close();
  el('closing').hidden = false;
  renderControls();
}

if (window.go?.desktop?.App && window.runtime) {
  const off = [window.runtime.EventsOn('omnishot:changed', queueReload), window.runtime.EventsOn('omnishot:error', showError), window.runtime.EventsOn('omnishot:closing', beginClosing)];
  window.addEventListener('pagehide', () => { for (const unsubscribe of off) unsubscribe(); observer.disconnect(); if (refreshTimer) clearTimeout(refreshTimer); }, { once: true });
  void reload();
} else {
  showError('OmniShotのデスクトップアプリから起動してください。');
  for (const button of document.querySelectorAll<HTMLButtonElement>('button')) button.disabled = true;
}
