// 仕様: docs/spec/web-ui-migration.md#画面と操作
import { icon } from './icons.js';
import { button } from './presentation.js';

export const shell = `
  <main class="workspace">
    <header class="fixed-area">
      <div id="update" class="update" hidden></div>
      <div class="titlebar">
        <div class="brand"><img src="/icon.png" alt="" width="36" height="36"><div><h1>OmniShot</h1><p>撮影から整理まで、ひとつの場所で。</p></div></div>
        <nav aria-label="アプリの操作">${button('diagnose', '接続確認', 'cable')}${button('help', '使い方', 'help')}${button('quit', '終了', 'quit', 'quiet')}</nav>
      </div>
      <section class="capture-panel" aria-label="撮影設定と端末操作">
        <!-- 仕様: docs/spec/web-ui-migration.md#画面と操作（設定と説明だけを折りたたみ、撮影操作を残す） -->
        <details id="capture-settings" class="capture-settings" open>
        <summary>${icon('camera')}<span>操作パネル</span><span id="capture-summary" class="capture-summary"></span></summary>
        <form id="settings" class="settings" novalidate>
          <!-- 仕様: docs/spec/web-ui-migration.md#保守性と操作の仕上げ -->
          <label>チェック間隔 <span class="input-unit"><input id="interval" type="number" min="0.1" max="30" step="0.1" value="0.3" aria-describedby="interval-error" required><span>秒</span></span><span id="interval-error" class="input-error" hidden></span></label>
          <label id="settling-field">静止待ち時間 <span class="input-unit"><input id="settling" type="number" min="0.1" max="30" step="0.1" value="1" aria-describedby="settling-error" required><span>秒</span></span><span id="settling-error" class="input-error" hidden></span></label>
          <label id="frames-field" hidden>判定回数 <span class="input-unit"><input id="frames" type="number" min="1" max="10" step="1" value="3" aria-describedby="frames-error" required><span>回</span></span><span id="frames-error" class="input-error" hidden></span></label>
          <label>撮影モード<select id="mode" aria-describedby="mode-help"><option>静的</option><option>動的</option></select></label>
          <label>ファイル名の接頭辞 <span class="optional">任意</span><input id="prefix" type="text" placeholder="例：ログイン手順" autocomplete="off"></label>
        </form>
        <!-- 仕様: docs/spec/web-ui-migration.md#画面と操作（モードの説明と操作できない理由） -->
        <p id="mode-help" class="control-hint">静的：画面の変化を検知してから、指定した待ち時間の後に撮影します。</p>
        </details>
        <p id="settings-error" class="field-error" role="alert" hidden></p>
        <div class="capture-actions">
          <label class="device-field">撮影する端末<select id="device" aria-label="撮影する端末"><option value="">端末を確認中…</option></select></label>
          ${button('refresh', '更新', 'refresh')}
          <!-- 仕様: docs/spec/web-ui-migration.md#画面と操作（状態と撮影操作をこの順で右寄せ） -->
          <div class="shutter-actions"><span id="status" role="status" class="status"><span id="status-text">準備中…</span></span>${button('manual', '手動撮影', 'camera', 'info')}${button('start', '自動撮影', 'play', 'primary')}${button('stop', '停止', 'stop', 'danger-outline')}</div>
        </div>
        <!-- 仕様: docs/spec/web-ui-migration.md#撮影の進捗と完了 -->
        <div class="capture-feedback" role="group" aria-label="撮影の進捗と完了">
          <span id="capture-progress">停止中</span>
          <span id="capture-result" role="status" aria-live="polite" aria-atomic="true">撮影完了の履歴はありません</span>
        </div>
        <p id="capture-hint" class="control-hint">端末の接続を確認しています。</p>
      </section>
      <div id="error" class="error" role="alert" hidden><span></span>${button('dismiss-error', '閉じる', 'close', 'icon-only')}</div>
      <!-- 仕様: docs/spec/web-ui-migration.md#画面と操作（操作パネル、ログ、ギャラリーの順） -->
      <details class="console" id="console"><summary>${icon('log')}<span>ログ</span><span id="log-last"></span></summary><pre id="logs" tabindex="0" aria-label="撮影ログ"></pre></details>
      <section class="library-bar" aria-label="画像の整理">
        <div class="library-heading"><h2>ギャラリー</h2><span id="count">0枚</span></div>
        <div class="selection-actions">${button('select-all', '全選択', 'check')}${button('clear', '選択解除', 'close', 'quiet')}${button('export', 'ZIP保存', 'download', 'info')}${button('delete', '削除', 'trash', 'danger-quiet')}</div>
        <div class="view-options"><select id="filter" aria-label="OSで絞り込み"><option>すべて</option><option>iOS</option><option>Android</option></select><select id="sort" aria-label="表示順"><option value="new">新しい順</option><option value="old">古い順</option></select></div>
      </section>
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
