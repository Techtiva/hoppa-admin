'use client';
import {
  AppBar, Avatar, Box, ButtonBase, Chip, Collapse, Container, Divider, Drawer, IconButton, LinearProgress, List, ListItemButton,
  ListItemIcon, ListItemText, Menu, MenuItem, Toolbar, Typography,
} from '@mui/material';
import AdminIcon from '@mui/icons-material/AdminPanelSettingsOutlined';
import AddressBookIcon from '@mui/icons-material/ContactsOutlined';
import ExpandLessIcon from '@mui/icons-material/ExpandLess';
import ExpandMoreIcon from '@mui/icons-material/ExpandMore';
import SessionsIcon from '@mui/icons-material/HistoryOutlined';
import LogoutIcon from '@mui/icons-material/Logout';
import MenuIcon from '@mui/icons-material/Menu';
import NoticesIcon from '@mui/icons-material/CampaignOutlined';
import PersonIcon from '@mui/icons-material/PersonOutlined';
import UsersIcon from '@mui/icons-material/PeopleOutlined';
import Link from 'next/link';
import { usePathname } from 'next/navigation';
import { createContext, useContext, useEffect, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { core } from '@/lib/api';
import type { Me } from '@/lib/types';
import { storeLanguage } from '@/lib/i18n';
import { useBrand } from './BrandProvider';
import { useLanguage } from './I18nProvider';
import Logo from './Logo';
import { useNotify } from './Notify';
import ThemeToggle from './ThemeToggle';

const MeContext = createContext<Me | null>(null);

/** The signed-in technician; null while it is still loading. */
export function useMe(): Me | null {
  return useContext(MeContext);
}

const DRAWER = 248;

type NavItem = { href: string; label: string; icon?: ReactNode; admin?: boolean; children?: NavItem[] };

const nav: NavItem[] = [
  { href: '/', label: 'nav.addressBook', icon: <AddressBookIcon /> },
  { href: '/sessions', label: 'nav.sessions', icon: <SessionsIcon /> },
  { href: '/users', label: 'nav.users', icon: <UsersIcon /> },
  { href: '/notices', label: 'nav.notices', icon: <NoticesIcon />, admin: true },
  {
    href: '/admin', label: 'nav.admin', icon: <AdminIcon />, admin: true, children: [
      { href: '/admin/users', label: 'nav.adminUsers' },
      { href: '/admin/roles', label: 'admin.roles' },
      { href: '/admin/groups', label: 'groups.title' },
      { href: '/admin/signin', label: 'adminAuth.tab' },
      { href: '/admin/clients', label: 'agents.nav' },
      { href: '/admin/ai', label: 'system.ai' },
      { href: '/admin/general', label: 'system.general' },
    ],
  },
];

const isActive = (href: string, pathname: string) =>
  href === '/' ? pathname === '/' : pathname === href || pathname.startsWith(href + '/');

export function Brand() {
  const brand = useBrand();
  return (
    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.25 }}>
      {brand.orgLogo && (
        <>
          {/* Plain <img>: brand logos are static files, next/image adds nothing here. */}
          {/* eslint-disable-next-line @next/next/no-img-element */}
          <img src={`/brand/${brand.orgLogo}`} alt={brand.organization} width={44} height={44} style={{ display: 'block' }} />
          <Box sx={{ width: '1px', alignSelf: 'stretch', my: 0.5, bgcolor: 'divider' }} />
        </>
      )}
      <Logo height={38} />
    </Box>
  );
}

export default function AppShell({ children }: { children: ReactNode }) {
  const pathname = usePathname();
  const notify = useNotify();
  const { t } = useTranslation();
  const language = useLanguage();
  const [me, setMe] = useState<Me | null>(null);
  const [menu, setMenu] = useState<HTMLElement | null>(null);
  const [mobileOpen, setMobileOpen] = useState(false);

  useEffect(() => {
    core.me().then(setMe, (e: Error) => notify(e.message, 'error'));
  }, [notify]);

  // The language is kept in the profile; adopt it on a computer that has not seen it yet.
  useEffect(() => {
    core.prefs().then((p) => {
      if (p.language && p.language !== language.current.code && language.available.some((l) => l.code === p.language)) {
        storeLanguage(p.language);
        window.location.reload();
      }
    }, () => {});
  }, [language]);

  useEffect(() => {
    if (me?.setup) window.location.replace('/setup');
  }, [me]);

  const items = nav.filter((n) => !n.admin || me?.permissions.admin);
  const initials = (me?.name || me?.email || '?').split(/[\s@.]+/).map((p) => p[0]).slice(0, 2).join('').toUpperCase();
  const close = () => setMobileOpen(false);

  const drawer = (
    <Box sx={{ display: 'flex', flexDirection: 'column', height: '100%', borderTop: 4, borderTopColor: 'primary.main' }}>
      <Box sx={{ p: 2 }}><Brand /></Box>
      <List component="nav" sx={{ flex: 1, overflowY: 'auto', px: 1 }}>
        {items.map((n) => <NavEntry key={n.href} item={n} pathname={pathname} onNavigate={close} />)}
      </List>
      <Divider />
      {me && (
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, p: 1 }}>
          <ButtonBase onClick={(e) => setMenu(e.currentTarget)} sx={{
            flex: 1, minWidth: 0, justifyContent: 'flex-start', gap: 1.25, p: 1, borderRadius: 1, textAlign: 'left',
            '&:hover': { bgcolor: 'action.hover' },
          }}>
            <Avatar sx={{ width: 32, height: 32, fontSize: 13 }}>{initials}</Avatar>
            <Box sx={{ minWidth: 0 }}>
              <Typography variant="body2" noWrap sx={{ fontWeight: 600 }}>{me.name || me.email}</Typography>
              <Typography variant="caption" color="text.secondary" noWrap component="div">{me.role_name || t('common.noRole')}</Typography>
            </Box>
          </ButtonBase>
          <ThemeToggle />
        </Box>
      )}
    </Box>
  );

  return (
    <Box sx={{ minHeight: '100vh', bgcolor: 'background.default', display: 'flex' }}>
      <AppBar position="fixed" color="inherit" elevation={0}
        sx={{ display: { md: 'none' }, borderTop: 4, borderTopColor: 'primary.main', borderBottom: 1, borderBottomColor: 'divider' }}>
        <Toolbar sx={{ gap: 1 }}>
          <IconButton edge="start" onClick={() => setMobileOpen(true)} aria-label={t('shell.openMenu')}><MenuIcon /></IconButton>
          <Brand />
        </Toolbar>
      </AppBar>
      <Box sx={{ width: { md: DRAWER }, flexShrink: { md: 0 } }}>
        <Drawer variant="temporary" open={mobileOpen} onClose={close} ModalProps={{ keepMounted: true }}
          sx={{ display: { xs: 'block', md: 'none' }, '& .MuiDrawer-paper': { width: DRAWER } }}>
          {drawer}
        </Drawer>
        <Drawer variant="permanent" open
          sx={{ display: { xs: 'none', md: 'block' }, '& .MuiDrawer-paper': { width: DRAWER, boxSizing: 'border-box' } }}>
          {drawer}
        </Drawer>
      </Box>
      {me && (
        <Menu anchorEl={menu} open={!!menu} onClose={() => setMenu(null)}
          anchorOrigin={{ vertical: 'top', horizontal: 'left' }} transformOrigin={{ vertical: 'bottom', horizontal: 'left' }}>
          <MenuItem disabled sx={{ flexDirection: 'column', alignItems: 'flex-start', opacity: '1 !important' }}>
            <Typography variant="body2">{me.label}</Typography>
            <Chip size="small" label={me.role_name || t('common.noRole')} sx={{ mt: 0.5 }} color={me.permissions.admin ? 'primary' : 'default'} />
            {me.auth_method && (
              <Typography variant="caption" color="text.secondary" sx={{ mt: 0.5 }}>
                {t('shell.signedInWith', { method: t(`authMethod.${me.auth_method}`, { defaultValue: me.auth_method }) })}
              </Typography>
            )}
          </MenuItem>
          <MenuItem component={Link} href="/profile" onClick={() => { setMenu(null); close(); }}>
            <PersonIcon fontSize="small" sx={{ mr: 1 }} /> {t('shell.profile')}
          </MenuItem>
          <MenuItem component="a" href="/logout">
            <LogoutIcon fontSize="small" sx={{ mr: 1 }} /> {t('shell.signOut')}
          </MenuItem>
        </Menu>
      )}
      <Box component="main" sx={{ flex: 1, minWidth: 0 }}>
        <Toolbar sx={{ display: { md: 'none' } }} />
        {!me && <LinearProgress />}
        <Container maxWidth="xl" sx={{ py: 3 }}>
          <MeContext.Provider value={me}>{children}</MeContext.Provider>
        </Container>
      </Box>
    </Box>
  );
}

const itemSx = {
  borderRadius: 1,
  mb: 0.25,
  '&.Mui-selected': { color: 'primary.main', '& .MuiListItemIcon-root': { color: 'primary.main' } },
};

/** A sidebar link, or a group (Administration) that expands to its pages. */
function NavEntry({ item, pathname, onNavigate }: { item: NavItem; pathname: string; onNavigate: () => void }) {
  const { t } = useTranslation();
  const active = isActive(item.href, pathname);
  // null until toggled: follows the current page, so Administration is open while one of its pages is shown.
  const [open, setOpen] = useState<boolean | null>(null);
  const label = (on: boolean, small = false) => (
    { primary: { variant: small ? 'body2' : 'body1', sx: { fontWeight: on ? 600 : small ? 400 : 500 } } } as const
  );

  if (!item.children) {
    return (
      <ListItemButton component={Link} href={item.href} selected={active} onClick={onNavigate} sx={itemSx}>
        <ListItemIcon sx={{ minWidth: 38 }}>{item.icon}</ListItemIcon>
        <ListItemText primary={t(item.label)} slotProps={label(active)} />
      </ListItemButton>
    );
  }
  const expanded = open ?? active;
  return (
    <>
      <ListItemButton onClick={() => setOpen(!expanded)} sx={itemSx} aria-expanded={expanded}>
        <ListItemIcon sx={{ minWidth: 38, color: active ? 'primary.main' : undefined }}>{item.icon}</ListItemIcon>
        <ListItemText primary={t(item.label)} slotProps={label(active)} />
        {expanded ? <ExpandLessIcon fontSize="small" /> : <ExpandMoreIcon fontSize="small" />}
      </ListItemButton>
      <Collapse in={expanded} unmountOnExit>
        <List disablePadding>
          {item.children.map((c) => {
            const on = isActive(c.href, pathname);
            return (
              <ListItemButton key={c.href} component={Link} href={c.href} selected={on} onClick={onNavigate}
                sx={{ ...itemSx, pl: 6.75, py: 0.6 }}>
                <ListItemText primary={t(c.label)} slotProps={label(on, true)} />
              </ListItemButton>
            );
          })}
        </List>
      </Collapse>
    </>
  );
}
