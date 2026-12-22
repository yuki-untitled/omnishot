// 仕様: docs/spec/web-ui-migration.md、docs/spec/capture-metadata.md
export interface Device { ID: string; Name: string; OS: string; Version: string; State: string }
export interface Item {
  File: string; Name: string; At: string; Session: number;
  Meta: { capturedAt: string; deviceName: string; os: string; osVersion: string; width: number; height: number; manual: boolean };
}
export interface Group { Session: { ID: number; Name: string; Started: string }; Items: Item[] }
export interface State {
  // 仕様: docs/spec/web-ui-migration.md#撮影の進捗と完了
  progress: { phase: string; stable: number; required: number; lastFile: string; lastConfirmed: number; lastManual: boolean };
  devices: Device[]; groups: Group[]; logs: string[]; busy: string; running: boolean; closing: boolean; version: string;
  // 仕様: docs/spec/gallery.md#一覧の更新負荷
  galleryRevision: number;
  galleryAddition?: { index: number; item: Item };
  release: { tag_name: string; html_url: string } | null;
}
export interface Settings { mode: string; prefix: string; interval: number; settling: number; frames: number }
// 仕様: docs/spec/setup-guide.md#windowsの接続サービスと導入案内
export interface Setup { Device: Device; Message: string; Action: string; InstallAppleDevices: boolean }
interface API {
  GetState(filter: string, newest: boolean): Promise<State>;
  // 仕様: docs/spec/gallery.md#一覧の更新負荷
  GetStateSince(filter: string, newest: boolean, revision: number): Promise<Omit<State, 'groups'> & { groups: Group[] | null }>;
  RefreshDevices(): Promise<void>;
  Configure(settings: Settings): Promise<void>;
  Capture(kind: string, id: string, settings: Settings): Promise<void>;
  Stop(): Promise<void>;
  Rename(file: string, name: string): Promise<void>;
  RenameSession(id: number, name: string): Promise<void>;
  Move(source: string, target: string, newest: boolean): Promise<void>;
  ResetOrder(): Promise<void>;
  Delete(files: string[]): Promise<void>;
  Export(files: string[], session: number, png: boolean): Promise<void>;
  Diagnose(): Promise<Setup[]>;
  SetupAction(id: string): Promise<string>;
  // 仕様: docs/spec/setup-guide.md#windowsの接続サービスと導入案内
  OpenAppleDevices(): Promise<void>;
  OpenRelease(): Promise<void>;
  Quit(): Promise<void>;
}
declare global {
  interface Window {
    go: { desktop: { App: API } };
    runtime: { EventsOn(name: string, callback: (...args: unknown[]) => void): () => void };
  }
}
export const api = (): API => window.go.desktop.App;
export const imageURL = (file: string, original = false): string => `/capture?file=${encodeURIComponent(file)}&size=${original ? 'original' : 'thumb'}`;
