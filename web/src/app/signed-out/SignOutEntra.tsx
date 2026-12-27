'use client';
import { signOut } from 'next-auth/react';
import { useEffect } from 'react';

/** Also ends the next-auth (Entra ID) session, so the next sign-in asks again. */
export default function SignOutEntra() {
  useEffect(() => {
    signOut({ redirect: false }).catch(() => {});
  }, []);
  return null;
}
