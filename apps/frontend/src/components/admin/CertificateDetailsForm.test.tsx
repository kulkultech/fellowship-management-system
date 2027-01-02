import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { CertificateDetailsForm } from './CertificateDetailsForm';
import type { Certificate } from '@/services/types';

const LOGO = 'data:image/png;base64,iVBORw0KGgo=';

const certificate = {
  id: 'c1',
  recipient_name: 'Ada Lovelace',
  metadata: {
    logos: [LOGO],
    period_start: '2026-10-05',
    period_end: '2027-01-12',
    signatories: [{ name: 'Ragil', role: 'Program Lead', organization: 'Kulkul' }],
  },
} as unknown as Certificate;

const render = (cert: Certificate | null) =>
  renderToStaticMarkup(
    <CertificateDetailsForm certificate={cert} defaultRecipientName="Ada" isPending={false} onSubmit={() => {}} />
  );

describe('CertificateDetailsForm', () => {
  it('summarizes logos, course dates and signatory organization', () => {
    const html = render(certificate);
    expect(html).toContain('5 Oct 2026 - 12 Jan 2027');
    expect(html).toContain(`src="${LOGO}"`);
    expect(html).toContain('Program Lead | Kulkul');
  });

  it('offers logo, course date and organization fields when generating', () => {
    const html = render(null);
    expect(html).toContain('Logos (0/6)');
    expect(html).toContain('Course Start Date');
    expect(html).toContain('Course End Date');
    expect(html).toContain('>Organization<');
  });
});
