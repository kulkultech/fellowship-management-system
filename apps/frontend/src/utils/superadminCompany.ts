/**
 * Which company a superadmin works in when they haven't picked one: the last company workspace they
 * opened, or Kulkul Technology before they have opened any.
 */
export const KULKUL_ORG_ID = '00000000-0000-0000-0000-000000000001';

const KEY = 'fellowhire:superadmin-company';

/** Notes the company workspace a superadmin just opened. */
export function rememberSuperadminCompany(orgId: string): void {
  try {
    localStorage.setItem(KEY, orgId);
  } catch {
    // Storage blocked: the default stays Kulkul
  }
}

/** The last company workspace opened, or Kulkul. */
export function defaultSuperadminCompany(): string {
  try {
    return localStorage.getItem(KEY) || KULKUL_ORG_ID;
  } catch {
    return KULKUL_ORG_ID;
  }
}

/** Forgets a remembered company that no longer exists, so the default goes back to Kulkul. */
export function forgetSuperadminCompany(orgId: string): void {
  try {
    if (localStorage.getItem(KEY) === orgId) localStorage.removeItem(KEY);
  } catch {
    // Nothing to forget
  }
}
