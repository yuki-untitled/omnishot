// 仕様: docs/spec/web-ui-migration.md#保守性と操作の仕上げ、docs/spec/screenshot-capture.md
import type { Settings } from './api.js';

export const settingFields = ['interval', 'settling', 'frames'] as const;
export type SettingField = typeof settingFields[number];
export type SettingErrors = Partial<Record<SettingField, string>>;

export function validateSettings(settings: Settings): SettingErrors {
  const errors: SettingErrors = {};
  const seconds = (value: number): boolean => Number.isFinite(value) && value >= .1 && value <= 30;
  if (!seconds(settings.interval)) errors.interval = '0.1〜30秒で入力してください。';
  if (settings.mode === '静的' && !seconds(settings.settling)) errors.settling = '0.1〜30秒で入力してください。';
  if (settings.mode === '動的' && (!Number.isInteger(settings.frames) || settings.frames < 1 || settings.frames > 10)) {
    errors.frames = '1〜10の整数で入力してください。';
  }
  return errors;
}

export function settingsSummary(settings: Settings): string {
  const value = (n: number, unit: string): string => Number.isFinite(n) && n > 0 ? `${n}${unit}` : '未入力';
  const condition = settings.mode === '静的'
    ? `静止待ち ${value(settings.settling, '秒')}`
    : `判定 ${value(settings.frames, '回')}`;
  return `${settings.mode} · 間隔 ${value(settings.interval, '秒')} · ${condition}`;
}
