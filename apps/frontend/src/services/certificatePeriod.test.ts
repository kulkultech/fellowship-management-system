import { describe, expect, it } from 'vitest';
import { formatCertificatePeriod, getCertificateDesign } from './types';

describe('formatCertificatePeriod', () => {
  it('drops the first year when both dates share it', () => {
    expect(formatCertificatePeriod('2023-06-12', '2023-09-01')).toBe('12 Jun - 1 Sep 2023');
  });

  it('keeps both years across a year boundary', () => {
    expect(formatCertificatePeriod('2026-10-05', '2027-01-12')).toBe('5 Oct 2026 - 12 Jan 2027');
  });

  it('returns nothing unless both dates are valid', () => {
    expect(formatCertificatePeriod('2026-10-05', '')).toBe('');
    expect(formatCertificatePeriod('', '2027-01-12')).toBe('');
    expect(formatCertificatePeriod('05/10/2026', '2027-01-12')).toBe('');
  });
});

describe('getCertificateDesign', () => {
  it('reads logos and dates, ignoring bad values', () => {
    expect(
      getCertificateDesign({ metadata: { logos: ['data:image/png;base64,AA', 3, ''], period_start: '2026-10-05' } })
    ).toEqual({ logos: ['data:image/png;base64,AA'], period_start: '2026-10-05', period_end: '' });
    expect(getCertificateDesign(null)).toEqual({ logos: [], period_start: '', period_end: '' });
  });
});
