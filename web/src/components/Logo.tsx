'use client';
import { Box } from '@mui/material';
import { brandName } from '@/lib/brand';
import { useBrand } from './BrandProvider';

/**
 * Product logo: the brand's mark (logo.svg) and the wordmark, name plus an
 * optional accent in the primary colour. The name and tagline use the
 * current text colour, so the logo works in light and dark mode.
 */
export default function Logo({ height = 40, tagline = true }: { height?: number; tagline?: boolean }) {
  const brand = useBrand();
  const showTagline = tagline && !!brand.tagline;
  return (
    <Box role="img" aria-label={brandName(brand)} sx={{ display: 'flex', alignItems: 'center', gap: `${height * 0.2}px` }}>
      {/* eslint-disable-next-line @next/next/no-img-element */}
      <img src="/brand/logo.svg" alt="" width={height} height={height} style={{ display: 'block' }} />
      <Box sx={{ lineHeight: 1, whiteSpace: 'nowrap' }}>
        <Box sx={{ fontSize: height * 0.56, letterSpacing: '-0.02em' }}>
          <Box component="span" sx={{ fontWeight: 700 }}>{brand.name}</Box>
          {brand.nameAccent && (
            <Box component="span" sx={{ fontWeight: 500, color: 'primary.main', ml: '1px' }}>{brand.nameAccent}</Box>
          )}
        </Box>
        {showTagline && (
          <Box sx={{ fontSize: height * 0.2, fontWeight: 600, opacity: 0.6, letterSpacing: '0.28em', textTransform: 'uppercase', mt: `${height * 0.08}px` }}>
            {brand.tagline}
          </Box>
        )}
      </Box>
    </Box>
  );
}
