import { afterEach, describe, expect, it } from 'vitest';
import { KULKUL_ORG_ID, defaultSuperadminCompany, forgetSuperadminCompany, rememberSuperadminCompany } from './superadminCompany';

const store = new Map<string, string>();
globalThis.localStorage ??= {
  getItem: (k: string) => store.get(k) ?? null,
  setItem: (k: string, v: string) => void store.set(k, v),
  removeItem: (k: string) => void store.delete(k),
  clear: () => store.clear(),
  key: () => null,
  length: 0,
} as Storage;

describe('superadmin default company', () => {
  afterEach(() => localStorage.clear());

  it('is Kulkul before any company was opened', () => {
    expect(defaultSuperadminCompany()).toBe(KULKUL_ORG_ID);
  });

  it('is the last company opened', () => {
    rememberSuperadminCompany('org-a');
    rememberSuperadminCompany('org-b');
    expect(defaultSuperadminCompany()).toBe('org-b');
  });

  it('goes back to Kulkul when the remembered company is gone', () => {
    rememberSuperadminCompany('org-deleted');
    forgetSuperadminCompany('org-other');
    expect(defaultSuperadminCompany()).toBe('org-deleted');
    forgetSuperadminCompany('org-deleted');
    expect(defaultSuperadminCompany()).toBe(KULKUL_ORG_ID);
  });
});
