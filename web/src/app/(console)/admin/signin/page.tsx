import { Suspense } from 'react';
import AdminAuth from '@/components/admin/AdminAuth';

export default function AdminSignInPage() {
  return (
    <Suspense>
      <AdminAuth />
    </Suspense>
  );
}
