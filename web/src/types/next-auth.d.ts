import 'next-auth/jwt';

declare module 'next-auth/jwt' {
  interface JWT {
    /** next-auth provider ID (Administration > Sign-in). */
    provider?: string;
    /** The user at the provider: Entra object ID, or the OIDC sub claim. */
    subject?: string;
    /** Groups from the token claim (not Entra ID: those come from Graph). */
    groups?: string[];
    /** The provider's match claim, matched against a Hoppa account's e-mail or username. */
    match?: string;
  }
}
