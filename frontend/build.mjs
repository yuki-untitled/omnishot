// 仕様: docs/spec/web-ui-migration.md（オフライン表示）
import { copyFile, cp, mkdir } from 'node:fs/promises';
await mkdir('dist', { recursive: true });
await Promise.all([
  copyFile('index.html', 'dist/index.html'),
  copyFile('src/style.css', 'dist/style.css'),
  copyFile('../assets/icon.png', 'dist/icon.png'),
  cp('help', 'dist/help', { recursive: true }),
]);
