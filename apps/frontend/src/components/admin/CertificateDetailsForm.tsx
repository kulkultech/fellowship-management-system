import React, { useState } from 'react';
import { ChevronLeft, ChevronRight, ImagePlus, PenLine, Plus, Save, Sparkles, Trash2, X } from 'lucide-react';
import toast from 'react-hot-toast';
import { SignaturePad } from './SignaturePad';
import {
  CERTIFICATE_DEFAULT_DESCRIPTION_TEXT,
  CERTIFICATE_DEFAULT_INTRO_TEXT,
  CERTIFICATE_MAX_LOGOS,
  formatCertificatePeriod,
  getCertificateDesign,
  getCertificateSignatories,
  getCertificateText,
  type Certificate,
  type CertificateSignatory,
  type GenerateCertificatePayload,
} from '@/services/types';

// Remembers the last signatories and body text used in this browser so admins don't re-enter them per fellow.
const LAST_DETAILS_KEY = 'fms:last-certificate-details';
const MAX_SIGNATORIES = 4;

type SignatoryDraft = { key: number; name: string; role: string; organization: string; signatureImage: string };

let nextDraftKey = 1;
const toDraft = (s?: Partial<CertificateSignatory>): SignatoryDraft => ({
  key: nextDraftKey++,
  name: s?.name || '',
  role: s?.role || '',
  organization: s?.organization || '',
  signatureImage: s?.signature_image || '',
});

type RememberedDetails = {
  signatories: CertificateSignatory[];
  intro_text: string;
  description_text: string;
  logos: string[];
  period_start: string;
  period_end: string;
};

const readDetails = (metadata: Record<string, unknown>): RememberedDetails => ({
  signatories: getCertificateSignatories({ metadata }),
  ...getCertificateText({ metadata }),
  ...getCertificateDesign({ metadata }),
});

function loadLastDetails(): RememberedDetails {
  try {
    const raw = localStorage.getItem(LAST_DETAILS_KEY);
    return readDetails(raw ? JSON.parse(raw) : {});
  } catch {
    return readDetails({});
  }
}

const MAX_LOGO_UPLOAD_BYTES = 5 * 1024 * 1024;
// Logos are re-encoded no larger than this so the stored data URL stays small
const LOGO_MAX_WIDTH = 480;
const LOGO_MAX_HEIGHT = 160;

function encodeLogo(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(new Error('Could not read the image'));
    reader.onload = () => {
      const img = new Image();
      img.onerror = () => reject(new Error('Could not read the image'));
      img.onload = () => {
        const scale = Math.min(1, LOGO_MAX_WIDTH / img.width, LOGO_MAX_HEIGHT / img.height);
        const canvas = document.createElement('canvas');
        canvas.width = Math.max(1, Math.round(img.width * scale));
        canvas.height = Math.max(1, Math.round(img.height * scale));
        canvas.getContext('2d')?.drawImage(img, 0, 0, canvas.width, canvas.height);
        resolve(canvas.toDataURL('image/png'));
      };
      img.src = String(reader.result);
    };
    reader.readAsDataURL(file);
  });
}

function saveLastDetails(value: RememberedDetails) {
  try {
    localStorage.setItem(LAST_DETAILS_KEY, JSON.stringify(value));
  } catch {
    // Storage unavailable or full; defaults are a convenience only
  }
}

interface CertificateDetailsFormProps {
  /** Existing certificate, or null when one hasn't been generated yet */
  certificate: Certificate | null | undefined;
  /** Fallback name when no certificate exists yet */
  defaultRecipientName: string;
  isPending: boolean;
  onSubmit: (payload: GenerateCertificatePayload) => void;
}

// Typography mirrors the candidate drawer's Profile and Reviewer Evaluation tabs
const sectionHeadingClass = 'subsection-title block';
const fieldLabelClass = 'text-slate-400 block font-medium';
const formLabelClass = 'field-label';
const inputClass = 'form-input disabled:opacity-60';
const textareaClass = 'form-textarea resize-none leading-relaxed disabled:opacity-60';

export const CertificateDetailsForm: React.FC<CertificateDetailsFormProps> = ({
  certificate,
  defaultRecipientName,
  isPending,
  onSubmit,
}) => {
  const isEdit = !!certificate;

  const buildInitial = () => {
    // Customized certificates show their saved values; new or auto-generated ones start from the last-used details
    const saved = readDetails(certificate?.metadata || {});
    const isCustomized =
      saved.signatories.length > 0 ||
      !!saved.intro_text ||
      !!saved.description_text ||
      saved.logos.length > 0 ||
      !!saved.period_start ||
      !!saved.period_end;
    const source = isCustomized ? saved : loadLastDetails();
    return {
      recipientName: certificate?.recipient_name || defaultRecipientName,
      introText: source.intro_text,
      descriptionText: source.description_text,
      logos: source.logos,
      periodStart: source.period_start,
      periodEnd: source.period_end,
      signatories: source.signatories.length > 0 ? source.signatories.map(toDraft) : [toDraft()],
    };
  };

  const [expanded, setExpanded] = useState(!isEdit);
  const [form, setForm] = useState(buildInitial);

  const updateSignatory = (key: number, patch: Partial<Omit<SignatoryDraft, 'key'>>) =>
    setForm((prev) => ({
      ...prev,
      signatories: prev.signatories.map((s) => (s.key === key ? { ...s, ...patch } : s)),
    }));

  const addSignatory = () =>
    setForm((prev) =>
      prev.signatories.length >= MAX_SIGNATORIES ? prev : { ...prev, signatories: [...prev.signatories, toDraft()] }
    );

  const removeSignatory = (key: number) =>
    setForm((prev) => ({ ...prev, signatories: prev.signatories.filter((s) => s.key !== key) }));

  const logoInputRef = React.useRef<HTMLInputElement>(null);

  const addLogos = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const files = Array.from(e.target.files || []);
    e.target.value = '';
    const room = CERTIFICATE_MAX_LOGOS - form.logos.length;
    if (files.length > room) toast.error(`A certificate fits at most ${CERTIFICATE_MAX_LOGOS} logos`);
    const added: string[] = [];
    for (const file of files.slice(0, Math.max(0, room))) {
      if (!['image/png', 'image/jpeg', 'image/webp'].includes(file.type)) {
        toast.error(`${file.name}: logos must be PNG, JPEG, or WebP images`);
        continue;
      }
      if (file.size > MAX_LOGO_UPLOAD_BYTES) {
        toast.error(`${file.name}: logo must be smaller than 5 MB`);
        continue;
      }
      try {
        added.push(await encodeLogo(file));
      } catch {
        toast.error(`${file.name}: could not read the image`);
      }
    }
    if (added.length > 0) {
      setForm((prev) => ({ ...prev, logos: [...prev.logos, ...added].slice(0, CERTIFICATE_MAX_LOGOS) }));
    }
  };

  const removeLogo = (index: number) =>
    setForm((prev) => ({ ...prev, logos: prev.logos.filter((_, i) => i !== index) }));

  const moveLogo = (index: number, delta: number) =>
    setForm((prev) => {
      const target = index + delta;
      if (target < 0 || target >= prev.logos.length) return prev;
      const logos = [...prev.logos];
      [logos[index], logos[target]] = [logos[target], logos[index]];
      return { ...prev, logos };
    });

  const submit = (sendEmail: boolean) => {
    const filled = form.signatories.filter(
      (s) => s.name.trim() || s.role.trim() || s.organization.trim() || s.signatureImage
    );
    if (filled.some((s) => !s.name.trim())) {
      toast.error('Each signatory needs a name');
      return;
    }
    const signatories: CertificateSignatory[] = filled.map((s) => ({
      name: s.name.trim(),
      role: s.role.trim(),
      organization: s.organization.trim(),
      signature_image: s.signatureImage,
    }));
    if (form.periodStart && form.periodEnd && form.periodEnd < form.periodStart) {
      toast.error('Course end date must be on or after the start date');
      return;
    }
    const details: RememberedDetails = {
      signatories,
      intro_text: form.introText.trim(),
      description_text: form.descriptionText.trim(),
      logos: form.logos,
      period_start: form.periodStart,
      period_end: form.periodEnd,
    };
    saveLastDetails(details);
    onSubmit({ send_email: sendEmail, recipient_name: form.recipientName.trim(), ...details });
  };

  if (!expanded) {
    const current = getCertificateSignatories(certificate);
    const text = getCertificateText(certificate);
    const design = getCertificateDesign(certificate);
    const period = formatCertificatePeriod(design.period_start, design.period_end);
    return (
      <div className="panel space-y-4 text-xs">
        <div className="flex items-center justify-between gap-3">
          <span className={sectionHeadingClass}>Certificate Details</span>
          <button
            type="button"
            onClick={() => {
              setForm(buildInitial());
              setExpanded(true);
            }}
            className="btn btn-sm btn-outline shrink-0"
          >
            <PenLine className="w-3.5 h-3.5" />
            <span>Edit Certificate Details</span>
          </button>
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div>
            <span className={fieldLabelClass}>Graduate Name</span>
            <span className="font-bold text-slate-900 text-sm">{certificate?.recipient_name}</span>
          </div>
          <div>
            <span className={fieldLabelClass}>Intro Line</span>
            {text.intro_text ? (
              <span className="font-bold text-slate-900">{text.intro_text}</span>
            ) : (
              <span className="italic text-slate-400">Default wording</span>
            )}
          </div>
          <div className="sm:col-span-2">
            <span className={fieldLabelClass}>Description</span>
            {text.description_text ? (
              <span className="font-bold text-slate-900 leading-relaxed whitespace-pre-line">{text.description_text}</span>
            ) : (
              <span className="italic text-slate-400">Default wording</span>
            )}
          </div>
          <div>
            <span className={fieldLabelClass}>Course Dates</span>
            {period ? (
              <span className="font-bold text-slate-900">{period}</span>
            ) : (
              <span className="italic text-slate-400">Not shown</span>
            )}
          </div>
          <div>
            <span className={fieldLabelClass}>Logos</span>
            {design.logos.length > 0 ? (
              <div className="flex flex-wrap items-center gap-2 mt-1">
                {design.logos.map((logo, i) => (
                  <img key={i} src={logo} alt={`Logo ${i + 1}`} className="h-7 max-w-[96px] object-contain" />
                ))}
              </div>
            ) : (
              <span className="italic text-slate-400">None</span>
            )}
          </div>
        </div>

        <div className="pt-3 border-t border-slate-200 space-y-3">
          <span className={sectionHeadingClass}>Signatories</span>
          {current.length === 0 ? (
            <p className="text-slate-500">No signatories set. The certificate shows "Fellowship Governing Board".</p>
          ) : (
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              {current.map((s, i) => (
                <div key={i} className="flex items-center gap-2.5 min-w-0">
                  {s.signature_image ? (
                    <img
                      src={s.signature_image}
                      alt={`Signature of ${s.name}`}
                      className="h-9 w-24 object-contain shrink-0 rounded-lg bg-slate-50 border border-slate-100"
                    />
                  ) : (
                    <div className="h-9 w-24 shrink-0 rounded-lg bg-slate-50 border border-dashed border-slate-200 flex items-center justify-center text-3xs text-slate-400 font-semibold">
                      No signature
                    </div>
                  )}
                  <div className="min-w-0">
                    <div className="font-bold text-slate-900 truncate">{s.name}</div>
                    <div className="text-slate-400 font-medium truncate">
                      {[s.role || 'Signatory', s.organization].filter(Boolean).join(' | ')}
                    </div>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    );
  }

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        submit(!isEdit);
      }}
      className="panel space-y-5"
    >
      <div className="space-y-4">
        <span className={sectionHeadingClass}>Certificate Text</span>

        <div>
          <label className={formLabelClass}>Graduate Name (Main Name)</label>
          <input
            type="text"
            value={form.recipientName}
            onChange={(e) => setForm((prev) => ({ ...prev, recipientName: e.target.value }))}
            placeholder={defaultRecipientName || 'Full name of the fellow'}
            maxLength={255}
            disabled={isPending}
            className={inputClass}
          />
          <p className="meta-text mt-1">
            Printed as the recipient. Leave as is to use the candidate's registered name.
          </p>
        </div>

        <div>
          <label className={formLabelClass}>Intro Line (above the name)</label>
          <input
            type="text"
            value={form.introText}
            onChange={(e) => setForm((prev) => ({ ...prev, introText: e.target.value }))}
            placeholder={CERTIFICATE_DEFAULT_INTRO_TEXT}
            maxLength={255}
            disabled={isPending}
            className={inputClass}
          />
        </div>

        <div>
          <label className={formLabelClass}>Description (below the name)</label>
          <textarea
            rows={3}
            value={form.descriptionText}
            onChange={(e) => setForm((prev) => ({ ...prev, descriptionText: e.target.value }))}
            placeholder={CERTIFICATE_DEFAULT_DESCRIPTION_TEXT}
            maxLength={1000}
            disabled={isPending}
            className={textareaClass}
          />
          <p className="meta-text mt-1">
            Shown before the program name. Leave empty to use the default wording.
          </p>
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div>
            <label className={formLabelClass}>Course Start Date</label>
            <input
              type="date"
              value={form.periodStart}
              onChange={(e) => setForm((prev) => ({ ...prev, periodStart: e.target.value }))}
              disabled={isPending}
              className={inputClass}
            />
          </div>
          <div>
            <label className={formLabelClass}>Course End Date</label>
            <input
              type="date"
              value={form.periodEnd}
              onChange={(e) => setForm((prev) => ({ ...prev, periodEnd: e.target.value }))}
              disabled={isPending}
              className={inputClass}
            />
          </div>
        </div>
        <p className="meta-text -mt-2">
          {formatCertificatePeriod(form.periodStart, form.periodEnd)
            ? `Printed after the program name: "from ${formatCertificatePeriod(form.periodStart, form.periodEnd)}".`
            : 'Fill both dates to print the course period after the program name.'}
        </p>
      </div>

      <div className="pt-4 border-t border-slate-200 space-y-3">
        <div className="flex items-center justify-between">
          <span className={sectionHeadingClass}>
            Logos ({form.logos.length}/{CERTIFICATE_MAX_LOGOS})
          </span>
          <button
            type="button"
            onClick={() => logoInputRef.current?.click()}
            disabled={isPending || form.logos.length >= CERTIFICATE_MAX_LOGOS}
            className="btn btn-sm btn-outline"
          >
            <ImagePlus className="w-3.5 h-3.5" />
            <span>Add Logo</span>
          </button>
          <input
            ref={logoInputRef}
            type="file"
            accept="image/png,image/jpeg,image/webp"
            multiple
            className="hidden"
            onChange={addLogos}
          />
        </div>
        {form.logos.length === 0 ? (
          <p className="text-xs text-slate-500">
            No logos. Partner and sponsor logos appear in the certificate's top right corner, in this order.
          </p>
        ) : (
          <div className="flex flex-wrap gap-3">
            {form.logos.map((logo, i) => (
              <div key={i} className="panel-muted flex flex-col items-center gap-2 !p-2">
                <img src={logo} alt={`Logo ${i + 1}`} className="h-10 w-28 object-contain" />
                <div className="flex items-center gap-1">
                  <button
                    type="button"
                    onClick={() => moveLogo(i, -1)}
                    disabled={isPending || i === 0}
                    className="btn btn-sm btn-outline !px-2"
                    aria-label={`Move logo ${i + 1} left`}
                  >
                    <ChevronLeft className="w-3.5 h-3.5" />
                  </button>
                  <button
                    type="button"
                    onClick={() => moveLogo(i, 1)}
                    disabled={isPending || i === form.logos.length - 1}
                    className="btn btn-sm btn-outline !px-2"
                    aria-label={`Move logo ${i + 1} right`}
                  >
                    <ChevronRight className="w-3.5 h-3.5" />
                  </button>
                  <button
                    type="button"
                    onClick={() => removeLogo(i)}
                    disabled={isPending}
                    className="btn btn-sm btn-danger-ghost !px-2"
                    aria-label={`Remove logo ${i + 1}`}
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
        <p className="meta-text">PNG with a transparent background works best.</p>
      </div>

      <div className="pt-4 border-t border-slate-200 space-y-3">
        <div className="flex items-center justify-between">
          <span className={sectionHeadingClass}>
            Signatories ({form.signatories.length}/{MAX_SIGNATORIES})
          </span>
          <button
            type="button"
            onClick={addSignatory}
            disabled={isPending || form.signatories.length >= MAX_SIGNATORIES}
            className="btn btn-sm btn-outline"
          >
            <Plus className="w-3.5 h-3.5" />
            <span>Add Signatory</span>
          </button>
        </div>

        {form.signatories.length === 0 && (
          <p className="text-xs text-slate-500">
            No signatories. The certificate will show "Fellowship Governing Board".
          </p>
        )}

        {form.signatories.map((s, i) => (
          <div key={s.key} className="panel-muted space-y-3">
            <div className="flex items-center justify-between">
              <span className="subsection-title">
                Signatory {i + 1}
              </span>
              <button
                type="button"
                onClick={() => removeSignatory(s.key)}
                disabled={isPending}
                className="btn btn-sm btn-danger-ghost"
                aria-label={`Remove signatory ${i + 1}`}
              >
                <Trash2 className="w-3.5 h-3.5" />
                <span>Remove</span>
              </button>
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <div>
                <label className={formLabelClass}>Name</label>
                <input
                  type="text"
                  value={s.name}
                  onChange={(e) => updateSignatory(s.key, { name: e.target.value })}
                  placeholder="e.g. Jane Doe"
                  maxLength={255}
                  disabled={isPending}
                  className={inputClass}
                />
              </div>
              <div>
                <label className={formLabelClass}>Role</label>
                <input
                  type="text"
                  value={s.role}
                  onChange={(e) => updateSignatory(s.key, { role: e.target.value })}
                  placeholder="e.g. Program Director"
                  maxLength={255}
                  disabled={isPending}
                  className={inputClass}
                />
              </div>
              <div>
                <label className={formLabelClass}>Organization</label>
                <input
                  type="text"
                  value={s.organization}
                  onChange={(e) => updateSignatory(s.key, { organization: e.target.value })}
                  placeholder="e.g. Kulkul"
                  maxLength={255}
                  disabled={isPending}
                  className={inputClass}
                />
              </div>
            </div>
            <div>
              <label className={formLabelClass}>Signature</label>
              <SignaturePad
                value={s.signatureImage}
                onChange={(v) => updateSignatory(s.key, { signatureImage: v })}
                disabled={isPending}
              />
            </div>
          </div>
        ))}
      </div>

      <div className="flex flex-wrap items-center justify-end gap-2 pt-1">
        {isEdit ? (
          <>
            <button
              type="button"
              onClick={() => setExpanded(false)}
              disabled={isPending}
              className="btn btn-sm btn-outline"
            >
              <X className="w-3.5 h-3.5" />
              <span>Cancel</span>
            </button>
            <button
              type="submit"
              disabled={isPending}
              className="btn btn-sm btn-primary"
            >
              <Save className="w-3.5 h-3.5" />
              <span>{isPending ? 'Saving...' : 'Save Certificate Details'}</span>
            </button>
          </>
        ) : (
          <>
            <button
              type="button"
              onClick={() => submit(false)}
              disabled={isPending}
              className="btn btn-sm btn-outline"
            >
              <span>Generate Only (No Email)</span>
            </button>
            <button
              type="submit"
              disabled={isPending}
              className="btn btn-sm btn-primary"
            >
              <Sparkles className="w-3.5 h-3.5 text-kulkul-orange" />
              <span>{isPending ? 'Generating...' : 'Generate & Email Certificate'}</span>
            </button>
          </>
        )}
      </div>
    </form>
  );
};
