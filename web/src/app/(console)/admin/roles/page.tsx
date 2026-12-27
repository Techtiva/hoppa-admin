'use client';
import AdminRoles from '@/components/admin/AdminRoles';
import { useAdminData } from '@/components/admin/AdminData';

export default function AdminRolesPage() {
  const { roles, groups, reload } = useAdminData();
  return <AdminRoles roles={roles} groups={groups} onChanged={reload} />;
}
