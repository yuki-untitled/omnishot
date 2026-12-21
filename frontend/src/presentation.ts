// 仕様: docs/spec/web-ui-migration.md#保守性と操作の仕上げ、docs/spec/setup-guide.md
import { icon } from './icons.js';
import type { Group, Setup } from './api.js';

export const escape = (s: string): string => s.replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]!);
export const button = (id: string, label: string, glyph: string, cls = ''): string => `<button id="${id}" class="${cls}" type="button" aria-label="${escape(label)}">${icon(glyph)}<span>${label}</span></button>`;
export const groupName = (g: Group): string => g.Session.ID === 0 ? '未分類' : g.Session.Name || `セッション ${g.Session.ID}`;

export function galleryMarkup(groups: Group[]): string {
  return groups.map(g => `
    <section class="session" data-session="${g.Session.ID}">
      <header class="session-header"><div><button class="session-name" data-action="rename-session" ${g.Session.ID === 0 ? 'disabled' : ''}><span>${escape(groupName(g))}</span>${g.Session.ID ? icon('edit') : ''}</button><span>${g.Items.length}枚${g.Session.ID ? ` · ${escape(new Date(g.Session.Started).toLocaleTimeString('ja-JP', { hour: '2-digit', minute: '2-digit' }))}` : ''}</span></div>
      <div class="session-actions"><button data-action="select-session">${icon('check')}<span>全選択</span></button><button data-action="export-session">${icon('download')}ZIP保存</button><button data-action="delete-session" class="danger-quiet">${icon('trash')}削除</button></div></header>
      <div class="cards">${g.Items.map(item => `<article class="card" data-file="${escape(item.File)}">
        <div class="card-image"><button data-action="preview" class="open-image" aria-label="${escape(item.Name || item.File)}を拡大"><img data-file="${escape(item.File)}" alt="${escape(item.Name || item.File)}" decoding="async"></button><label class="card-checkbox"><input type="checkbox" aria-label="${escape(item.Name || item.File)}を選択"></label>${item.Meta.manual ? '<span class="manual-badge">手動</span>' : ''}</div>
        <div class="card-footer"><button data-action="rename" class="image-name" title="${escape(item.Name || item.File)} — クリックして編集">${escape(item.Name || item.File)}</button>${item.Session ? `<button class="grip" draggable="true" aria-label="ドラッグして並べ替え" title="ドラッグして並べ替え">${icon('grip')}</button>` : ''}</div>
      </article>`).join('')}</div>
    </section>`).join('');
}

export function diagnosticsMarkup(results: Setup[]): string {
  return `<div class="diagnostics">${['iOS', 'Android'].map(os => `<section><h3>${os === 'iOS' ? 'iPhone' : 'Android'}</h3>${results.filter(r => r.Device.OS === os).map(r => `<article><h4>${escape(r.Device.Name || (r.Device.ID ? r.Device.ID.slice(-6) : '未接続'))}</h4><p>${escape(r.Message)}</p>${r.Action ? `<button data-setup="${escape(r.Device.ID)}">${escape(r.Action)}</button>` : ''}${r.InstallAppleDevices ? '<button type="button" data-apple-devices>Appleデバイスを入手</button>' : ''}</article>`).join('') || '<p>USBで端末を接続してください。</p>'}</section>`).join('')}</div><button id="diagnose-again">${icon('refresh')}状態を更新</button>`;
}
