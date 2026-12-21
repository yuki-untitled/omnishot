// 仕様: docs/spec/windows-distribution.md#実現内容what
// Keep the documented entry point; Go's PNG codec preserves alpha at every size.
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
execFileSync('go', ['run', './cmd/windowsicon'], {
  cwd: fileURLToPath(new URL('../../', import.meta.url)),
  stdio: 'inherit',
});
