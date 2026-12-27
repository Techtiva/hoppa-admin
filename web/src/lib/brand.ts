/**
 * A brand: the name, colours and logos an organisation shows in the console.
 * Loaded on the server from BRAND_DIR (see lib/server/brand.ts and
 * docs/branding.md) and handed to the browser through BrandProvider.
 */
export interface BrandColors {
  /** Buttons, links, active tab, the bar along the top. */
  primary: string;
  primaryDark: string;
  /** Second accent (success/info states). */
  secondary: string;
  secondaryLight: string;
  warning: string;
  /** Background of warning boxes. */
  warningLight: string;
  /** Borders and dividers in light mode. */
  divider: string;
}

export interface Brand {
  /** Product name, e.g. "Hoppa". With nameAccent the wordmark reads name + accent in two colours. */
  name: string;
  nameAccent: string;
  /** Short line under the wordmark; empty for none. */
  tagline: string;
  /** The program on users' computers that shows ID and PIN (the agent's app); empty: the product name. */
  appName: string;
  /** Organisation running the service, e.g. "Exempelstad"; empty for none. */
  organization: string;
  colors: BrandColors;
  /** The organisation's own logo or crest, shown beside the product logo; null for none. */
  orgLogo: string | null;
  /** File name of the favicon in the brand folder; the logo when null. */
  favicon: string | null;
  /** Language for users who have not chosen one (e.g. "en", "sv"). */
  defaultLanguage: string;
}

export const brandName = (b: Brand) => b.name + b.nameAccent;
export const appName = (b: Brand) => b.appName || brandName(b);
