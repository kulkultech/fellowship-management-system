import React, { useEffect, useState } from 'react';
import { useParams, Link } from 'react-router-dom';
import {
  Award,
  Share2,
  Printer,
  Copy,
  ExternalLink,
  ShieldCheck,
  AlertCircle,
  Check,
  ArrowLeft,
} from 'lucide-react';
import toast from 'react-hot-toast';
import { credentialService } from '@/services/credentialService';
import {
  CERTIFICATE_DEFAULT_DESCRIPTION_TEXT,
  CERTIFICATE_DEFAULT_INTRO_TEXT,
  formatCertificatePeriod,
  getCertificateDesign,
  getCertificateSignatories,
  getCertificateText,
  type CertificateSignatory,
  type PublicCertificateVerification,
} from '@/services/types';
import { Navbar } from '@/components/Navbar';
import { Footer } from '@/components/Footer';

export const CertificateVerificationPage: React.FC = () => {
  const { certificateNumber } = useParams<{ certificateNumber: string }>();
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [data, setData] = useState<PublicCertificateVerification | null>(null);

  useEffect(() => {
    if (!certificateNumber) {
      setError('Certificate number is missing.');
      setLoading(false);
      return;
    }

    credentialService
      .verifyCertificatePublic(certificateNumber)
      .then((res) => {
        setData(res);
        setLoading(false);
      })
      .catch((err) => {
        console.error('Failed to verify certificate', err);
        setError(
          err.response?.data?.message ||
            'Certificate record could not be found or has been revoked.'
        );
        setLoading(false);
      });
  }, [certificateNumber]);

  const handleCopyLink = () => {
    const url = window.location.href;
    navigator.clipboard.writeText(url);
    toast.success('Verification link copied to clipboard!');
  };

  const handlePrint = () => {
    window.print();
  };

  if (loading) {
    return (
      <div className="min-h-screen bg-slate-50 flex flex-col justify-between">
        <Navbar />
        <div className="flex-1 flex flex-col items-center justify-center p-4">
          <div className="w-10 h-10 border-4 border-kulkul-purple/30 border-t-kulkul-purple rounded-full animate-spin mb-4" />
          <p className="text-sm font-bold text-kulkul-purple">Verifying credential on FellowHire Registry...</p>
        </div>
        <Footer />
      </div>
    );
  }

  if (error || !data) {
    return (
      <div className="min-h-screen bg-slate-50 flex flex-col justify-between">
        <Navbar />
        <div className="flex-1 flex items-center justify-center p-4">
          <div className="max-w-md w-full content-card text-center">
            <div className="w-14 h-14 mx-auto bg-rose-50 border border-rose-200 text-rose-600 rounded-2xl flex items-center justify-center mb-4">
              <AlertCircle className="w-7 h-7" />
            </div>
            <h1 className="heading-page mb-2">Unverified Credential</h1>
            <p className="text-sm text-slate-600 mb-6 leading-relaxed">
              {error || 'The certificate identifier provided does not match any official FellowHire issuance.'}
            </p>
            <Link to="/" className="btn btn-md btn-primary w-full">
              <ArrowLeft className="w-4 h-4" /> Return to Homepage
            </Link>
          </div>
        </div>
        <Footer />
      </div>
    );
  }

  const certText = getCertificateText(data.certificate);
  const design = getCertificateDesign(data.certificate);
  const period = formatCertificatePeriod(design.period_start, design.period_end);
  const savedSignatories = getCertificateSignatories(data.certificate);
  const signatories: CertificateSignatory[] =
    savedSignatories.length > 0
      ? savedSignatories
      : [{ name: 'Fellowship Governing Board', role: 'Authorized Signatory', organization: data.organization_name }];
  // Signature columns narrow as more people sign, so up to four fit on one row
  const signatoryWidth = ['27cqw', '27cqw', '24cqw', '18cqw'][Math.min(signatories.length, 4) - 1];

  const programLabel = data.track_name ? `${data.program_name} – ${data.track_name}` : data.program_name;
  const description = (certText.description_text || CERTIFICATE_DEFAULT_DESCRIPTION_TEXT).trim();
  const recognition = `${description} ${programLabel}${period ? ` from ${period}` : ''}.`;

  const formattedDate = new Date(data.issue_date).toLocaleDateString('en-GB', {
    day: 'numeric',
    month: 'long',
    year: 'numeric',
  });
  const verifyHost = (() => {
    try {
      return new URL(data.verification_url || window.location.href).host;
    } catch {
      return window.location.host;
    }
  })();

  return (
    <div className="min-h-screen bg-slate-50 text-slate-900 flex flex-col justify-between selection:bg-kulkul-orange/20 selection:text-kulkul-purple print:block print:min-h-0 print:bg-white print:p-0">
      {/* Print as one A4 landscape page with no browser margins, so the PDF looks
          the same in every browser. Zero margins also leave no room for the
          browser's own date, title and URL lines. Only applies while this page is open. */}
      <style>{'@page { size: A4 landscape; margin: 0; }'}</style>
      {/* Top Navbar (Hidden in print) */}
      <div className="print:hidden">
        <Navbar />
      </div>

      <main className="flex-1 py-10 px-4 sm:px-6 lg:px-8 max-w-5xl mx-auto w-full print:p-0 print:max-w-none">
        {/* Navigation & Action Toolbar (Hidden in print) */}
        <div className="mb-6 flex flex-col sm:flex-row items-center justify-between gap-4 print:hidden">
          <Link
            to="/"
            className="inline-flex items-center gap-1.5 text-xs font-bold text-slate-600 hover:text-kulkul-purple transition"
          >
            <ArrowLeft className="w-4 h-4" /> Back to FellowHire
          </Link>
          <div className="flex items-center gap-3">
            <button
              onClick={handleCopyLink}
              className="btn btn-md btn-outline"
            >
              <Copy className="w-4 h-4 text-slate-500" />
              <span>Copy Link</span>
            </button>
            {data.linked_in_url && (
              <a
                href={data.linked_in_url}
                target="_blank"
                rel="noreferrer"
                className="btn btn-md btn-outline"
              >
                <Share2 className="w-4 h-4" />
                <span>Add to LinkedIn</span>
              </a>
            )}
            <button
              onClick={handlePrint}
              className="btn btn-md btn-primary"
            >
              <Printer className="w-4 h-4" />
              <span>Print / PDF</span>
            </button>
          </div>
        </div>

        {/* Verification Status (Hidden in print) */}
        <div className="mb-8 pb-6 border-b border-slate-200 flex flex-col md:flex-row md:items-start justify-between gap-4 print:hidden">
          <div className="flex items-start gap-3">
            <ShieldCheck
              className={`w-6 h-6 shrink-0 mt-0.5 ${data.valid ? 'text-emerald-600' : 'text-rose-600'}`}
            />
            <div>
              <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                <h2 className="section-title">Official Verified Certificate</h2>
                {data.valid ? (
                  <span className="inline-flex items-center gap-1 text-xs font-bold text-emerald-700">
                    <Check className="w-3.5 h-3.5" />
                    Valid &amp; active
                  </span>
                ) : (
                  <span className="inline-flex items-center gap-1 text-xs font-bold text-rose-700">
                    <AlertCircle className="w-3.5 h-3.5" />
                    No longer valid
                  </span>
                )}
              </div>
              <p className="text-xs text-slate-600 mt-1 leading-relaxed">
                Conferred upon <strong className="text-slate-900">{data.recipient_name}</strong> for completing{' '}
                <strong className="text-slate-900">{data.program_name}</strong>. Authenticated against the FellowHire Credential Board.
              </p>
            </div>
          </div>
          <div className="shrink-0 font-mono text-xs text-slate-500 space-y-0.5 pl-9 md:pl-0 md:text-right">
            <div>Certificate ID: <span className="font-bold text-slate-800">{data.certificate_number}</span></div>
            <div>Verification Hash: <span className="font-bold text-slate-800">{data.verification_code}</span></div>
          </div>
        </div>

        {/* Printable certificate. Sizes use cqw (percent of the sheet's width) so the
            layout is identical on screen and on the printed A4 page; max() keeps text
            readable on phones, where the sheet grows taller instead. */}
        <div className="certificate-sheet relative flex flex-col bg-white aspect-[297/210] [container-type:inline-size] rounded-2xl border border-slate-200 shadow-lg text-[#1B2157] print:border-0 print:rounded-none print:shadow-none">
          {/* Soft background shapes */}
          <div className="absolute inset-0 overflow-hidden rounded-[inherit] pointer-events-none" aria-hidden="true">
            <svg className="w-full h-full" viewBox="0 0 1000 707" preserveAspectRatio="none">
              <path d="M0 0 H215 C250 60 190 120 200 190 C210 265 150 300 60 290 C30 287 12 280 0 275 Z" fill="#EEF4FB" />
              <path d="M1000 707 H590 C600 640 700 610 760 560 C810 515 800 420 880 390 C930 372 975 385 1000 400 Z" fill="#EEF4FB" />
              <path d="M0 95 C80 120 125 190 110 280 C98 350 40 385 0 400" fill="none" stroke="#F6EBE2" strokeWidth="4" />
              <path d="M1000 145 C930 160 900 230 925 300 C950 370 900 440 845 470" fill="none" stroke="#F6EBE2" strokeWidth="4" />
            </svg>
          </div>

          <div className="relative flex-1 flex flex-col items-center text-center px-[7cqw] pt-[4cqw] pb-[2.6cqw]">
            {/* Partner logos */}
            <div className="w-full flex items-center justify-end gap-[2cqw] min-h-[4cqw]">
              {design.logos.map((logo, i) => (
                <img key={i} src={logo} alt="" className="h-[max(24px,3.6cqw)] max-w-[12cqw] object-contain" />
              ))}
            </div>

            <div className="mt-[2.4cqw] text-[max(18px,3.1cqw)] font-semibold tracking-tight leading-tight">
              {data.program_name}
            </div>

            <h1 className="mt-[3cqw] text-[max(26px,5.4cqw)] font-extrabold tracking-tight leading-none">
              Certificate of Completion
            </h1>

            <p className="mt-[3cqw] text-[max(13px,1.9cqw)] leading-snug">
              {certText.intro_text || CERTIFICATE_DEFAULT_INTRO_TEXT}
            </p>

            <div
              className={`mt-[2.2cqw] font-serif font-semibold text-[#EF5B40] leading-tight ${
                data.recipient_name.length > 40
                  ? 'text-[max(22px,3.4cqw)]'
                  : data.recipient_name.length > 28
                    ? 'text-[max(24px,3.9cqw)]'
                    : 'text-[max(26px,4.6cqw)]'
              }`}
            >
              {data.recipient_name}
            </div>

            <p className="mt-[2.6cqw] max-w-[76cqw] text-[max(12px,1.6cqw)] font-bold leading-relaxed whitespace-pre-line">
              {recognition}
            </p>

            {/* Signatories */}
            <div className="mt-auto pt-[3cqw] w-full flex flex-wrap items-start justify-center gap-x-[3.5cqw] gap-y-[3cqw]">
              {signatories.map((sig, i) => (
                <div key={i} className="max-w-full" style={{ width: `max(140px, ${signatoryWidth})` }}>
                  <div className="relative h-[5cqw] min-h-[36px]">
                    {sig.signature_image && (
                      <img
                        src={sig.signature_image}
                        alt={`Signature of ${sig.name}`}
                        className="absolute left-1/2 -translate-x-1/2 -bottom-[1.2cqw] h-[6.5cqw] min-h-[46px] max-w-full object-contain"
                      />
                    )}
                  </div>
                  <div className="h-[2px] bg-[#EF5B40]" />
                  <div className="mt-[1cqw] text-[max(11px,1.3cqw)] font-bold leading-snug">{sig.name}</div>
                  <div className="mt-[0.4cqw] text-[max(10px,1.2cqw)] font-semibold leading-snug">
                    {sig.role || 'Signatory'}
                    {sig.organization && (
                      <>
                        <span className="text-[#EF5B40] mx-[0.5cqw]">|</span>
                        {sig.organization}
                      </>
                    )}
                  </div>
                </div>
              ))}
            </div>

            {/* Verification line */}
            <div className="mt-[2.4cqw] text-[max(9px,0.95cqw)] text-slate-400 font-medium">
              Certificate ID {data.certificate_number} · Issued {formattedDate} · Verify at {verifyHost}/verify/certificate/
              {data.certificate_number}
            </div>
          </div>
        </div>

        {/* Associated Open Badges Section (Hidden in print) */}
        {data.badges && data.badges.length > 0 && (
          <div className="mt-12 print:hidden">
            <div className="flex items-center justify-between mb-4">
              <div>
                <h3 className="section-title flex items-center gap-2">
                  <Award className="w-5 h-5 text-kulkul-purple" />
                  <span>Associated Open Badges (v2.0)</span>
                </h3>
                <p className="section-subtitle">
                  Verified digital credentials complying with IMS Global / 1EdTech Open Badges specifications.
                </p>
              </div>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
              {data.badges.map((b) => (
                <div
                  key={b.id}
                  className="panel flex items-center gap-4"
                >
                  <div className="w-16 h-16 shrink-0 bg-purple-50/70 border border-purple-100 rounded-2xl p-2 flex items-center justify-center shadow-2xs">
                    <img src={b.image_url} alt={b.name} className="w-full h-full object-contain filter drop-shadow-sm" />
                  </div>
                  <div className="flex-1 min-w-0">
                    <div className="meta-text">
                      <span className="font-bold text-kulkul-purple">
                        {b.badge_type === 'member' ? 'Cohort Member' : 'Program Graduate'}
                      </span>
                      <span> &middot; {new Date(b.issued_at).toLocaleDateString()}</span>
                    </div>
                    <h4 className="card-title truncate mt-1">{b.name}</h4>
                    <p className="text-xs text-slate-500 line-clamp-2 mt-0.5 leading-relaxed">{b.description}</p>
                    <div className="mt-2.5">
                      <Link
                        to={`/verify/badge/${b.id}`}
                        className="btn btn-sm btn-outline"
                      >
                        <span>View Badge Assertion</span>
                        <ExternalLink className="w-3.5 h-3.5" />
                      </Link>
                    </div>
                  </div>
                </div>
              ))}
            </div>
          </div>
        )}
      </main>

      {/* Footer (Hidden in print) */}
      <div className="print:hidden">
        <Footer />
      </div>
    </div>
  );
};
