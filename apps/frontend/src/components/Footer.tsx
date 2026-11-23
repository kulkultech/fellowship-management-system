import React from 'react';
import { Link } from 'react-router-dom';

export const Footer: React.FC = () => {
  return (
    <footer className="mt-auto border-t border-slate-200/80 bg-slate-50 py-10 sm:py-12">
      <div className="w-full px-4 sm:px-8 lg:px-12 flex flex-col sm:flex-row items-center justify-between gap-6">
        {/* Brand & Copyright */}
        <div className="flex flex-col sm:flex-row items-center gap-3 sm:gap-4 text-center sm:text-left">
          {/* FellowHire is the brand; Kulkul appears small beside it, as its maker */}
          <div className="flex items-center gap-3">
            <Link to="/" className="flex items-center">
              <img src="/fellowhire-logo.svg" alt="FellowHire" className="h-6 w-auto" />
            </Link>
            <span className="flex items-center gap-1.5 text-xs font-medium text-slate-500">
              by
              {/* The Kulkul file has wide built-in padding, so it needs more height to read at text size */}
              <img src="/kulkul-logo.svg" alt="Kulkul" className="h-8 -my-2 w-auto object-contain" />
            </span>
          </div>
          <span className="hidden sm:inline-block text-slate-300">|</span>
          <p className="text-xs text-slate-500 font-medium">
            &copy; {new Date().getFullYear()} Kulkul Tech &middot; All rights reserved.
          </p>
        </div>

        {/* Navigation Links */}
        <div className="flex flex-wrap items-center justify-center gap-5 sm:gap-6 text-xs font-semibold text-slate-600">
          <Link to="/" className="hover:text-kulkul-purple transition">
            Home
          </Link>
          <Link to="/candidate/dashboard" className="hover:text-kulkul-purple transition">
            Candidate Portal
          </Link>
          <Link to="/register-company" className="hover:text-kulkul-purple transition">
            Register Company
          </Link>
          <Link to="/privacy" className="hover:text-kulkul-purple transition">
            Privacy Policy
          </Link>
          <Link to="/terms" className="hover:text-kulkul-purple transition">
            Terms of Service
          </Link>
          <Link to="/admin/login" className="text-kulkul-purple hover:underline font-bold">
            Sign In
          </Link>
        </div>
      </div>
    </footer>
  );
};
