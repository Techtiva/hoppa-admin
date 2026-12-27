import 'server-only';
import { createAnthropic } from '@ai-sdk/anthropic';
import { createAzure } from '@ai-sdk/azure';
import { createOpenAI } from '@ai-sdk/openai';
import type { LanguageModel } from 'ai';
import { BACKEND_URL } from '@/lib/server/auth';

/**
 * AI assistant settings, configured in Administration > AI assistant and read
 * from the core server (with API keys) over the internal network. The browser
 * only ever learns model IDs and labels, never keys or URLs.
 *
 * A model ID is "<provider id>:<model>". Provider types:
 *   anthropic   Claude API
 *   openai      OpenAI API
 *   azure       Azure OpenAI (the model is the deployment name)
 *   ollama      Ollama's OpenAI-compatible endpoint
 *   compatible  any other OpenAI-compatible server (vLLM, LM Studio, LiteLLM, ...)
 * Another provider (AWS Bedrock, Google Vertex, ...) is one @ai-sdk package and
 * one case in providerModel below.
 */

export type AiProviderType = 'anthropic' | 'openai' | 'azure' | 'ollama' | 'compatible';

export interface AiProvider {
  id: string;
  type: AiProviderType;
  name: string;
  api_key?: string;
  base_url: string;
  resource: string;
  api_version: string;
}

export interface AiSettings {
  enabled: boolean;
  screenshots: boolean;
  retention_days: number;
  requests_per_hour: number;
  max_output_tokens: number;
  default_model: string;
  providers: AiProvider[];
  models: { provider: string; model: string; label: string }[];
}

export interface AiModelOption {
  id: string;
  label: string;
}

/** Earlier messages the model sees, and the history the viewer loads. */
export const maxHistoryMessages = 40;

let cached: { at: number; settings: AiSettings } | null = null;

/** The current settings, from the core server (cached for a few seconds). */
export async function aiSettings(): Promise<AiSettings> {
  if (cached && Date.now() - cached.at < 10_000) return cached.settings;
  const res = await fetch(`${BACKEND_URL}/internal/ai`, {
    cache: 'no-store',
    headers: { 'X-Internal-Key': process.env.INTERNAL_KEY ?? '' },
  });
  if (!res.ok) throw new Error(`AI settings: ${res.status}`);
  cached = { at: Date.now(), settings: (await res.json()) as AiSettings };
  return cached.settings;
}

export async function aiEnabled(): Promise<boolean> {
  return (await aiSettings().catch(() => null))?.enabled ?? false;
}

/** Second switch: technicians may attach the remote screen to a question. */
export async function aiScreenshotsEnabled(): Promise<boolean> {
  const s = await aiSettings();
  return s.enabled && s.screenshots;
}

export async function aiModels(): Promise<AiModelOption[]> {
  return (await aiSettings()).models.map((m) => ({ id: `${m.provider}:${m.model}`, label: m.label || m.model }));
}

export async function defaultModel(): Promise<string | null> {
  const s = await aiSettings();
  const ids = s.models.map((m) => `${m.provider}:${m.model}`);
  return ids.find((id) => id === s.default_model) ?? ids[0] ?? null;
}

export async function aiLimits() {
  const s = await aiSettings();
  return {
    requestsPerHour: s.requests_per_hour,
    maxMessageChars: 8000,
    maxOutputTokens: s.max_output_tokens,
    maxHistoryMessages,
    /** A screenshot as a data URL; the viewer sends JPEG scaled to at most 1600 px. */
    maxImageChars: 3_000_000,
  };
}

/** Returns the model for an allowed ID, or null for anything not configured. */
export async function resolveModel(id: string): Promise<LanguageModel | null> {
  const s = await aiSettings();
  const m = s.models.find((x) => `${x.provider}:${x.model}` === id);
  const p = m && s.providers.find((x) => x.id === m.provider);
  return m && p ? providerModel(p, m.model) : null;
}

/** A model from explicit provider settings (Administration's test button uses unsaved ones). */
export function providerModel(p: Omit<AiProvider, 'id' | 'name'>, model: string): LanguageModel | null {
  const baseURL = p.base_url || undefined;
  switch (p.type) {
    case 'anthropic':
      return createAnthropic({ apiKey: p.api_key, baseURL })(model);
    case 'openai':
      return createOpenAI({ apiKey: p.api_key, baseURL })(model);
    case 'azure':
      // The model is the deployment name; chat completions work with every deployment.
      return createAzure({
        apiKey: p.api_key,
        resourceName: baseURL ? undefined : p.resource,
        baseURL,
        apiVersion: p.api_version || undefined,
      }).chat(model);
    case 'ollama':
    case 'compatible':
      // OpenAI-compatible chat completions endpoint; a key only if the server wants one.
      return createOpenAI({ name: p.type, apiKey: p.api_key || 'none', baseURL }).chat(model);
    default:
      return null;
  }
}
