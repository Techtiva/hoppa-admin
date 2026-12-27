'use client';
import { Stack } from '@mui/material';
import AdminInstallers from '@/components/admin/AdminInstallers';
import { AdminAgentSecurity } from '@/components/admin/AdminSystem';

export default function AdminClientsPage() {
  return (
    <Stack spacing={2}>
      <AdminAgentSecurity />
      <AdminInstallers />
    </Stack>
  );
}
