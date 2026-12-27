'use client';
import AdminClientGroups from '@/components/admin/AdminClientGroups';
import { useAdminData } from '@/components/admin/AdminData';

export default function AdminGroupsPage() {
  const { groups, reload } = useAdminData();
  return <AdminClientGroups groups={groups} onChanged={reload} />;
}
