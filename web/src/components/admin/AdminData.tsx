'use client';
import { Alert } from '@mui/material';
import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { core } from '@/lib/api';
import type { Group, Role, UserRow } from '@/lib/types';
import { useMe } from '../AppShell';
import { useNotify } from '../Notify';

type AdminData = { users: UserRow[]; roles: Role[]; groups: Group[]; reload: () => void };

const AdminContext = createContext<AdminData>({ users: [], roles: [], groups: [], reload: () => {} });

/** Users, roles and client groups, shared by the Administration pages. */
export function useAdminData() {
  return useContext(AdminContext);
}

export function AdminDataProvider({ children }: { children: ReactNode }) {
  const me = useMe();
  const notify = useNotify();
  const { t } = useTranslation();
  const [users, setUsers] = useState<UserRow[]>([]);
  const [roles, setRoles] = useState<Role[]>([]);
  const [groups, setGroups] = useState<Group[]>([]);
  const isAdmin = !!me?.permissions.admin;

  const reload = useCallback(() => {
    Promise.all([core.users(), core.roles(), core.groups()]).then(
      ([u, r, g]) => { setUsers(u); setRoles(r); setGroups(g); },
      (e: Error) => notify(e.message, 'error'),
    );
  }, [notify]);

  useEffect(() => {
    if (isAdmin) reload();
  }, [isAdmin, reload]);

  if (me && !isAdmin) return <Alert severity="warning">{t('admin.adminOnly')}</Alert>;

  return <AdminContext.Provider value={{ users, roles, groups, reload }}>{children}</AdminContext.Provider>;
}
