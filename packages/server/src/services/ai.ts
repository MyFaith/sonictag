import type { AiApiType, AiSettings, TrackRecord } from '@sonictag/shared';

export interface AiTrackHint {
  index: number;
  title: string;
  artist?: string;
  album?: string;
}

export interface AiAlbumRecognitionResult {
  artist?: string;
  album?: string;
  tracks: AiTrackHint[];
}

const ENDPOINT_SUFFIX: Record<AiApiType, string> = {
  openai: '/chat/completions',
  anthropic: '/messages',
  'openai-responses': '/responses',
};

/**
 * Resolve the final request endpoint from user-configured baseUrl and apiType.
 * Accepts either a full endpoint URL (e.g. https://api.openai.com/v1/chat/completions)
 * or a base URL (e.g. https://api.openai.com/v1 or https://api.deepseek.com).
 */
export function resolveAiEndpoint(baseUrl: string, apiType: AiApiType): string {
  const trimmed = baseUrl.trim().replace(/\/+$/, '');
  if (!trimmed) {
    throw new Error('请先填写请求的 URL');
  }

  const suffix = ENDPOINT_SUFFIX[apiType];
  if (trimmed.endsWith(suffix)) {
    return trimmed;
  }

  // If user passed a versioned base path like .../v1 or .../v2, append suffix directly
  if (/\/v\d+(?:alpha|beta)?$/i.test(trimmed)) {
    return `${trimmed}${suffix}`;
  }

  // Otherwise append /v1 + suffix (standard OpenAI / Anthropic convention)
  return `${trimmed}/v1${suffix}`;
}

export async function callAiModel(
  ai: AiSettings,
  systemPrompt: string,
  userPrompt: string,
  timeoutMs = 25000
): Promise<string> {
  if (!ai.apiKey?.trim()) {
    throw new Error('请先填写 API Key');
  }
  if (!ai.model?.trim()) {
    throw new Error('请先填写模型名称');
  }

  const endpoint = resolveAiEndpoint(ai.baseUrl, ai.apiType);
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
  };

  let baseBody: Record<string, unknown>;
  let noThinkingExtras: Record<string, unknown> = {};
  if (ai.apiType === 'anthropic') {
    headers['x-api-key'] = ai.apiKey.trim();
    headers['anthropic-version'] = '2023-06-01';
    baseBody = {
      model: ai.model.trim(),
      max_tokens: 2048,
      temperature: 0.2,
      system: systemPrompt,
      messages: [{ role: 'user', content: userPrompt }],
    };
    noThinkingExtras = {
      thinking: { type: 'disabled' },
    };
  } else if (ai.apiType === 'openai-responses') {
    headers.Authorization = `Bearer ${ai.apiKey.trim()}`;
    baseBody = {
      model: ai.model.trim(),
      instructions: systemPrompt,
      input: userPrompt,
    };
    noThinkingExtras = {
      reasoning: { effort: 'none' },
    };
  } else {
    headers.Authorization = `Bearer ${ai.apiKey.trim()}`;
    baseBody = {
      model: ai.model.trim(),
      temperature: 0.2,
      messages: [
        { role: 'system', content: systemPrompt },
        { role: 'user', content: userPrompt },
      ],
    };
    noThinkingExtras = {
      reasoning_effort: 'none',
    };
  }

  let res = await fetch(endpoint, {
    method: 'POST',
    headers,
    body: JSON.stringify({ ...baseBody, ...noThinkingExtras }),
    signal: AbortSignal.timeout(timeoutMs),
  });

  let rawText = await res.text();
  // Fallback for models/endpoints that reject explicit reasoning/thinking-disable fields
  if (
    res.status === 400 &&
    Object.keys(noThinkingExtras).length > 0 &&
    /reasoning|thinking|effort|unknown|unrecognized|unsupported|extra_forbidden/i.test(rawText)
  ) {
    res = await fetch(endpoint, {
      method: 'POST',
      headers,
      body: JSON.stringify(baseBody),
      signal: AbortSignal.timeout(timeoutMs),
    });
    rawText = await res.text();
  }
  if (!res.ok) {
    let errDetail = rawText.slice(0, 240);
    try {
      const parsed = JSON.parse(rawText) as {
        error?: { message?: string } | string;
        message?: string;
      };
      if (typeof parsed.error === 'string') errDetail = parsed.error;
      else if (parsed.error?.message) errDetail = parsed.error.message;
      else if (parsed.message) errDetail = parsed.message;
    } catch {
      // keep raw snippet
    }
    throw new Error(`AI 请求失败 (HTTP ${res.status}): ${errDetail}`);
  }

  const data = JSON.parse(rawText) as Record<string, unknown>;
  if (ai.apiType === 'anthropic') {
    const content = Array.isArray(data.content) ? data.content : [];
    const textBlock = content.find(
      (b): b is { type?: string; text?: string } =>
        Boolean(b && typeof b === 'object' && (b as { type?: string }).type === 'text')
    );
    return (textBlock?.text || '').trim();
  }

  if (ai.apiType === 'openai-responses') {
    if (typeof data.output_text === 'string' && data.output_text.trim()) {
      return data.output_text.trim();
    }
    const output = Array.isArray(data.output) ? data.output : [];
    for (const item of output) {
      if (!item || typeof item !== 'object') continue;
      if ((item as { type?: string }).type === 'reasoning') continue;
      const content = (item as { content?: unknown }).content;
      if (!Array.isArray(content)) continue;
      for (const part of content) {
        if (
          part &&
          typeof part === 'object' &&
          typeof (part as { text?: unknown }).text === 'string'
        ) {
          return ((part as { text: string }).text || '').trim();
        }
      }
    }
    return '';
  }

  // OpenAI Chat Completions
  const choices = Array.isArray(data.choices) ? data.choices : [];
  const first = choices[0] as { message?: { content?: string } } | undefined;
  return (first?.message?.content || '').trim();
}

export async function testAiConnection(
  ai: AiSettings
): Promise<{ endpoint: string; reply: string }> {
  const endpoint = resolveAiEndpoint(ai.baseUrl, ai.apiType);
  const reply = await callAiModel(
    ai,
    'You are a concise assistant.',
    'Reply with exactly: OK',
    15000
  );
  return {
    endpoint,
    reply: reply || 'OK',
  };
}

export function extractJsonObject(text: string): unknown {
  const fenced = text.match(/```(?:json)?\s*([\s\S]*?)```/i);
  const candidate = (fenced ? fenced[1] : text).trim();
  const start = candidate.indexOf('{');
  const end = candidate.lastIndexOf('}');
  if (start >= 0 && end > start) {
    return JSON.parse(candidate.slice(start, end + 1));
  }
  return JSON.parse(candidate);
}

export interface AiResolutionOutcome {
  result: AiAlbumRecognitionResult | null;
  debug: {
    endpoint: string;
    model: string;
    durationMs: number;
    rawReply?: string;
    error?: string;
  };
}

/**
 * Ask the configured AI model to normalize/translate messy filenames, English-translated
 * SACD titles, or Cantonese/English artist aliases into standard search queries for
 * music platforms.
 */
export async function resolveTracksWithAi(
  ai: AiSettings,
  tracks: TrackRecord[],
  folderHint?: string
): Promise<AiResolutionOutcome> {
  const startedAt = Date.now();
  let endpoint = ai.baseUrl || '';
  try {
    endpoint = resolveAiEndpoint(ai.baseUrl, ai.apiType);
  } catch {
    // keep raw baseUrl for debug log
  }

  if (!ai.enabled || !ai.apiKey?.trim() || !ai.model?.trim() || tracks.length === 0) {
    return {
      result: null,
      debug: {
        endpoint,
        model: ai.model || '',
        durationMs: 0,
        error: 'AI 未启用或配置不完整',
      },
    };
  }

  const systemPrompt = [
    '你是一个专业的音乐曲库元数据识别助手。',
    '用户会提供本地音乐文件夹名以及曲目列表（包含文件名、原始标签、音轨号和时长）。',
    '原始标签可能存在：英文意译歌名（如港台 SACD 抓轨把中文歌翻成英文）、英文艺名（如 Alan Tam 实为 谭咏麟）、繁体中文、格式标签（[FLAC]/[24-88]）或音轨编号杂乱。',
    '请结合文件夹名、艺人、专辑名、音轨顺序与每首歌时长，推断出每首歌曲最准确的标准发行名称（若原曲为中文/粤语/日语歌曲，请还原为其标准原版歌名与艺人名，以便后续去网易云/QQ音乐等平台精确检索）。',
    '必须只输出合法 JSON，不要包含多余解释，格式如下：',
    '{"artist":"标准艺人名","album":"标准专辑名","tracks":[{"index":0,"title":"标准歌名","artist":"标准艺人名","album":"标准专辑名"}]}',
  ].join('\n');

  const lines = tracks.map((t, idx) => {
    const dur = t.originalMeta.duration ? `${t.originalMeta.duration}s` : '未知时长';
    const trk = t.originalMeta.trackNumber ? `#${t.originalMeta.trackNumber}` : '-';
    return `${idx}. 文件="${t.fileName}" | 标题="${t.originalMeta.title || ''}" | 歌手="${t.originalMeta.artist || ''}" | 专辑="${t.originalMeta.album || ''}" | 音轨=${trk} | 时长=${dur}`;
  });

  const userPrompt = [
    folderHint ? `文件夹名: ${folderHint}` : '',
    '曲目列表:',
    ...lines,
  ]
    .filter(Boolean)
    .join('\n');

  let raw = '';
  try {
    raw = await callAiModel(ai, systemPrompt, userPrompt, 45000);
    const parsed = extractJsonObject(raw) as {
      artist?: unknown;
      album?: unknown;
      tracks?: Array<{
        index?: unknown;
        title?: unknown;
        artist?: unknown;
        album?: unknown;
      }>;
    };

    const resultTracks: AiTrackHint[] = [];
    if (Array.isArray(parsed.tracks)) {
      for (const item of parsed.tracks) {
        if (!item || typeof item !== 'object') continue;
        const index = Number(item.index);
        const title = typeof item.title === 'string' ? item.title.trim() : '';
        if (!Number.isInteger(index) || index < 0 || index >= tracks.length || !title) {
          continue;
        }
        resultTracks.push({
          index,
          title,
          artist: typeof item.artist === 'string' ? item.artist.trim() || undefined : undefined,
          album: typeof item.album === 'string' ? item.album.trim() || undefined : undefined,
        });
      }
    }

    const durationMs = Date.now() - startedAt;
    console.log(
      `[SonicTag AI] ${ai.apiType} (${ai.model}) ${durationMs}ms | folder=${folderHint || '-'} | tracks=${resultTracks.length}/${tracks.length}\n${raw.slice(0, 1500)}`
    );

    return {
      result: {
        artist: typeof parsed.artist === 'string' ? parsed.artist.trim() || undefined : undefined,
        album: typeof parsed.album === 'string' ? parsed.album.trim() || undefined : undefined,
        tracks: resultTracks,
      },
      debug: {
        endpoint,
        model: ai.model,
        durationMs,
        rawReply: raw.slice(0, 2000),
      },
    };
  } catch (err) {
    const durationMs = Date.now() - startedAt;
    const errMsg = err instanceof Error ? err.message : String(err);
    console.error(
      `[SonicTag AI Error] ${ai.apiType} (${ai.model}) ${durationMs}ms | ${errMsg}${raw ? `\nRaw reply:\n${raw.slice(0, 1500)}` : ''}`
    );
    return {
      result: null,
      debug: {
        endpoint,
        model: ai.model,
        durationMs,
        rawReply: raw ? raw.slice(0, 2000) : undefined,
        error: errMsg,
      },
    };
  }
}
