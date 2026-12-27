import { Box, Button, Card, CardContent, Typography } from '@mui/material';
import { connection } from 'next/server';
import { Brand } from '@/components/AppShell';
import { brandName } from '@/lib/brand';
import { getBrand } from '@/lib/server/brand';
import { serverT } from '@/lib/server/i18n';
import SignOutEntra from './SignOutEntra';

export default async function SignedOut() {
  await connection();
  const brand = await getBrand();
  const t = await serverT();
  return (
    <Box sx={{ minHeight: '100vh', display: 'grid', placeItems: 'center', bgcolor: 'background.default', p: 2 }}>
      <SignOutEntra />
      <Card sx={{ maxWidth: 420, width: '100%', textAlign: 'center' }}>
        <CardContent sx={{ p: 4 }}>
          <Brand />
          <Typography variant="h5" sx={{ mt: 2, mb: 1 }}>{t('signedOut.title')}</Typography>
          <Typography color="text.secondary" sx={{ mb: 3 }}>{t('signedOut.message', { product: brandName(brand) })}</Typography>
          <Button variant="contained" href="/login">{t('signedOut.again')}</Button>
        </CardContent>
      </Card>
    </Box>
  );
}
