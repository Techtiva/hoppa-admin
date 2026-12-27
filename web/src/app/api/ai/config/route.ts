import { aiUser } from '@/lib/server/ai/access';
import { aiModels, aiScreenshotsEnabled, defaultModel } from '@/lib/server/ai/config';

export interface AiConfig {
  models: { id: string; label: string }[];
  default: string | null;
  /** The technician may attach a screenshot of the remote screen. */
  screenshots: boolean;
}

export async function GET(request: Request) {
  const auth = await aiUser(request);
  if ('error' in auth) return auth.error;
  const config: AiConfig = {
    models: await aiModels(),
    default: await defaultModel(),
    screenshots: (await aiScreenshotsEnabled()) && auth.user.permissions.ai_screenshot,
  };
  return Response.json(config);
}
