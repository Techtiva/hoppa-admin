'use client';
import { Box, Card, CardContent, Typography } from '@mui/material';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api } from '@/lib/api';
import type { Stats } from '@/app/api/stats/route';
import { useBrand } from './BrandProvider';

function Stat({ label, value, accent }: { label: string; value: number | string; accent: string }) {
  return (
    <Card sx={{ borderTop: `4px solid ${accent}` }}>
      <CardContent>
        <Typography variant="body2" color="text.secondary">{label}</Typography>
        <Typography variant="h4" sx={{ fontWeight: 600, fontVariantNumeric: 'tabular-nums' }}>{value}</Typography>
      </CardContent>
    </Card>
  );
}

export default function StatsCards({ online, refreshKey }: { online: number; refreshKey: number }) {
  const { colors } = useBrand();
  const { t } = useTranslation();
  const [stats, setStats] = useState<Stats | null>(null);

  useEffect(() => {
    api<Stats>('GET', '/api/stats').then(setStats, () => setStats(null));
  }, [refreshKey]);

  return (
    <Box sx={{ display: 'grid', gap: 2, gridTemplateColumns: { xs: 'repeat(2, 1fr)', md: 'repeat(4, 1fr)' } }}>
      <Stat accent={colors.secondaryLight} label={t('stats.online')} value={stats ? `${online} / ${stats.devices}` : online} />
      <Stat accent={colors.primary} label={t('stats.sessions24h')} value={stats?.sessions_24h ?? '–'} />
      <Stat accent={colors.warningLight} label={t('stats.wrongPins24h')} value={stats?.wrong_pins_24h ?? '–'} />
      <Stat accent={colors.divider} label={t('stats.technicians7d')} value={stats?.technicians_7d ?? '–'} />
    </Box>
  );
}
