import type { ReactNode } from 'react';
import { AdminDataProvider } from '@/components/admin/AdminData';

export default function AdminLayout({ children }: { children: ReactNode }) {
  return <AdminDataProvider>{children}</AdminDataProvider>;
}
