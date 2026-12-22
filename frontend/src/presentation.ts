// 仕様: docs/spec/web-ui-migration.md#保守性と操作の仕上げ、docs/spec/setup-guide.md
import { icon } from './icons.js';
import type { Group, Item, Setup } from './api.js';

export const escape = (s: string): string => s.replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]!);
export const button = (id: string, label: string, glyph: string, cls = ''): string => `<button id="${id}" class="${cls}" type="button" aria-label="${escape(label)}">${icon(glyph)}<span>${label}</span></button>`;
export const groupName = (g: Group): string => g.Session.ID === 0 ? '未分類' : g.Session.Name || `セッション ${g.Session.ID}`;

// 仕様: docs/spec/gallery.md#一覧の更新負荷
export const sessionSummary = (g: Group): string => `${g.Items.length}枚${g.Session.ID ? ` · ${new Date(g.Session.Started).toLocaleTimeString('ja-JP', { hour: '2-digit', minute: '2-digit' })}` : ''}`;

// 仕様: docs/spec/gallery.md#一覧の更新負荷
export function cardMarkup(item: Item): string {
  const file = escape(item.File), name = escape(item.Name || item.File);
  return `<article class="card" data-file="${file}">
    <div class="card-image"><button data-action="preview" class="open-image" aria-label="${name}を拡大"><img data-file="${file}" alt="${name}" decoding="async"></button><label class="card-checkbox"><input type="checkbox" aria-label="${name}を選択"></label>${item.Meta.manual ? '<span class="manual-badge">手動</span>' : ''}</div>
    <div class="card-footer"><button data-action="rename" class="image-name" title="${name} — クリックして編集">${name}</button>${item.Session ? `<button class="grip" draggable="true" aria-label="ドラッグして並べ替え" title="ドラッグして並べ替え">${icon('grip')}</button>` : ''}</div>
  </article>`;
}

export function galleryMarkup(groups: Group[]): string {
  return groups.map(g => `
    <section class="session" data-session="${g.Session.ID}">
      <header class="session-header"><div><button class="session-name" data-action="rename-session" ${g.Session.ID === 0 ? 'disabled' : ''}><span>${escape(groupName(g))}</span>${g.Session.ID ? icon('edit') : ''}</button><span class="session-summary">${escape(sessionSummary(g))}</span></div>
      <div class="session-actions"><button data-action="select-session">${icon('check')}<span>全選択</span></button><button data-action="export-session">${icon('download')}ZIP保存</button><button data-action="delete-session" class="danger-quiet">${icon('trash')}削除</button></div></header>
      <div class="cards">${g.Items.map(cardMarkup).join('')}</div>
    </section>`).join('');
}

export function diagnosticsMarkup(results: Setup[]): string {
  return `<div class="diagnostics">${['iOS', 'Android'].map(os => `<section><h3>${os === 'iOS' ? 'iPhone' : 'Android'}</h3>${results.filter(r => r.Device.OS === os).map(r => `<article><h4>${escape(r.Device.Name || (r.Device.ID ? r.Device.ID.slice(-6) : '未接続'))}</h4><p>${escape(r.Message)}</p>${r.Action ? `<button data-setup="${escape(r.Device.ID)}">${escape(r.Action)}</button>` : ''}${r.InstallAppleDevices ? '<button type="button" data-apple-devices>Appleデバイスを入手</button>' : ''}</article>`).join('') || '<p>USBで端末を接続してください。</p>'}</section>`).join('')}</div><button id="diagnose-again">${icon('refresh')}状態を更新</button>`;
}
