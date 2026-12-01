/** Optional search metadata for known models.
 * The live plaza response determines which homepage cards exist.
 * Sources are for maintainers only; no external links are rendered on cards.
 */
export const homeModelFamilies = ['gpt', 'claude', 'gemini'] as const
export type HomeModelFamily = typeof homeModelFamilies[number]

export interface HomeModelCard {
  id: string
  family: HomeModelFamily
  provider: string
  descriptionKey: string
  /** Localized keywords for searching by task. */
  tagKeys: readonly string[]
  source: string
  verifiedAt: string
}

export const HOME_MODEL_CATALOG_DATE = '2026-11-28'
export const homeModelCatalog: readonly HomeModelCard[] = [
  {
    id: 'gpt-6-astra', family: 'gpt', provider: 'OpenAI',
    descriptionKey: 'homeModels.descriptions.gpt_6_astra',
    tagKeys: ['homeModels.tags.deep_reasoning', 'homeModels.tags.research_briefs'],
    source: 'https://developers.openai.com/api/docs/models/gpt-6-astra.md', verifiedAt: HOME_MODEL_CATALOG_DATE,
  },
  {
    id: 'gpt-6.1-sol', family: 'gpt', provider: 'OpenAI',
    descriptionKey: 'homeModels.descriptions.gpt_6_1_sol',
    tagKeys: ['homeModels.tags.debugging', 'homeModels.tags.tool_use'],
    source: 'https://developers.openai.com/api/docs/models/gpt-6.1-sol.md', verifiedAt: HOME_MODEL_CATALOG_DATE,
  },
  {
    id: 'gpt-6.1-terra', family: 'gpt', provider: 'OpenAI',
    descriptionKey: 'homeModels.descriptions.gpt_6_1_terra',
    tagKeys: ['homeModels.tags.visual_understanding', 'homeModels.tags.editing'],
    source: 'https://developers.openai.com/api/docs/models/gpt-6.1-terra.md', verifiedAt: HOME_MODEL_CATALOG_DATE,
  },
  {
    id: 'gpt-6-luna', family: 'gpt', provider: 'OpenAI',
    descriptionKey: 'homeModels.descriptions.gpt_6_luna',
    tagKeys: ['homeModels.tags.batch_classification', 'homeModels.tags.structured_output'],
    source: 'https://developers.openai.com/api/docs/models/gpt-6-luna.md', verifiedAt: HOME_MODEL_CATALOG_DATE,
  },
  {
    id: 'gpt-5.6-sol', family: 'gpt', provider: 'OpenAI',
    descriptionKey: 'homeModels.descriptions.gpt_5_6_sol',
    tagKeys: ['homeModels.tags.document_comparison', 'homeModels.tags.long_context'],
    source: 'https://developers.openai.com/api/docs/models/gpt-5.6-sol.md', verifiedAt: HOME_MODEL_CATALOG_DATE,
  },
  {
    id: 'claude-opus-5-5', family: 'claude', provider: 'Anthropic',
    descriptionKey: 'homeModels.descriptions.claude_opus_5_5',
    tagKeys: ['homeModels.tags.refactoring', 'homeModels.tags.regression_testing'],
    source: 'https://platform.claude.com/docs/en/models/opus-5-5/overview', verifiedAt: HOME_MODEL_CATALOG_DATE,
  },
  {
    id: 'claude-sonnet-5-5', family: 'claude', provider: 'Anthropic',
    descriptionKey: 'homeModels.descriptions.claude_sonnet_5_5',
    tagKeys: ['homeModels.tags.sql_queries', 'homeModels.tags.data_analysis'],
    source: 'https://platform.claude.com/docs/en/models/sonnet-5-5/overview', verifiedAt: HOME_MODEL_CATALOG_DATE,
  },
  {
    id: 'gemini-4-carbon', family: 'gemini', provider: 'Google',
    descriptionKey: 'homeModels.descriptions.gemini_4_carbon',
    tagKeys: ['homeModels.tags.video_analysis', 'homeModels.tags.cross_referencing'],
    source: 'https://aistudio.google.com/docs/models/gemini-4-carbon', verifiedAt: HOME_MODEL_CATALOG_DATE,
  },
]
