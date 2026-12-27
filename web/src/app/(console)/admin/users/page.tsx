'use client';
import AdminUsers from '@/components/admin/AdminUsers';
import { useAdminData } from '@/components/admin/AdminData';

export default function AdminUsersPage() {
  const { users, roles, groups, reload } = useAdminData();
  return <AdminUsers users={users} roles={roles} groups={groups} onChanged={reload} />;
}
