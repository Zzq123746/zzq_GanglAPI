<template>
  <section class="content-editor">
    <div class="content-editor-heading">
      <div><h3>{{ t(`siteContent.${kind}Title`) }}</h3><p>{{ t(`siteContent.${kind}Hint`) }}</p></div>
      <a :href="`/templates/${kind === 'docs' ? 'api-docs' : 'faq'}.md`" download class="content-editor-link">{{ t('siteContent.template') }}</a>
    </div>
    <div class="content-editor-tools">
      <button type="button" class="btn btn-secondary btn-sm" :disabled="importing" @click="fileInput?.click()">{{ t(importing ? 'common.loading' : 'siteContent.import') }}</button>
      <input ref="fileInput" type="file" :disabled="importing" accept=".zip,.html,.htm,.md,.markdown,.txt,application/zip,text/markdown,text/plain" class="hidden" :aria-label="t('siteContent.import')" @change="importFile" />
      <span>{{ t('siteContent.fileHint', { size: SITE_CONTENT_LIMITS[kind] / 1024 }) }}</span>
      <button v-if="modelValue" type="button" class="content-editor-link" :disabled="importing" @click="clearDraft">{{ t('siteContent.clear') }}</button>
    </div>
    <div v-if="archive && documents.length > 1" class="content-archive-picker">
      <label :for="pageSelectId">{{ t('siteContent.selectPage') }}</label>
      <select :id="pageSelectId" v-model="selectedDocument" class="input" :disabled="importing">
        <option v-for="document in documents" :key="document.path" :value="document.path">{{ document.path }}</option>
      </select>
      <p>{{ t('siteContent.pageHint') }}</p>
      <div><button type="button" class="btn btn-secondary btn-sm" :disabled="importing" @click="importSelectedPage">{{ t('siteContent.importPage') }}</button><button type="button" class="content-editor-link" :disabled="importing" @click="resetArchive">{{ t('common.cancel') }}</button></div>
    </div>
    <p v-if="importMessage" role="status" class="content-editor-message">{{ importMessage }}</p>
    <p v-if="warning" role="status" class="content-editor-warning">{{ warning }}</p>
    <p v-if="error || validationError" role="alert" class="text-sm text-red-600 dark:text-red-300">{{ error || validationError }}</p>
    <div class="content-editor-tabs" role="group" :aria-label="t(`siteContent.${kind}Title`)">
      <button type="button" :aria-pressed="!preview" @click="preview = false">{{ t('siteContent.edit') }}</button>
      <button type="button" :aria-pressed="preview" @click="preview = true">{{ t('siteContent.preview') }}</button>
    </div>
    <textarea v-if="!preview" :disabled="importing" :value="modelValue || ''" :aria-label="t(`siteContent.${kind}Title`)" :placeholder="t(`siteContent.${kind}Placeholder`)" class="input content-editor-input" rows="10" @input="emit('update:modelValue', ($event.target as HTMLTextAreaElement).value)"></textarea>
    <div v-else class="content-editor-preview">
      <p v-if="!modelValue?.trim()" class="text-sm text-gray-500">{{ t('siteContent.emptyPreview') }}</p>
      <template v-else-if="kind === 'faq'">
        <details v-for="(item, index) in faqs" :key="index" open><summary><span class="site-faq-question" v-html="item.questionHtml || item.question"></span></summary><SiteMarkdown :content="item.answer" /></details>
        <SiteMarkdown v-if="faqFooter" :content="faqFooter" />
      </template>
      <SiteMarkdown v-else :content="modelValue" />
    </div>
    <p class="content-editor-save-hint">{{ t('siteContent.saveHint') }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import SiteMarkdown from '@/components/common/SiteMarkdown.vue'
import { siteFAQFooter, prepareSiteImport, parseSiteFAQs, readSiteContentFile, siteContentError, SITE_CONTENT_LIMITS, type SiteContentKind } from '@/utils/siteContent'
import { importSiteArchive, type SiteArchiveDocument } from '@/api/admin/siteContent'
import { MAX_SITE_ARCHIVE_BYTES, rewriteSiteArchiveImages, siteArchiveReferences } from '@/utils/siteContentArchive'
import { extractApiErrorMessage } from '@/utils/apiError'
const props = defineProps<{ modelValue?: string; kind: SiteContentKind }>()
const emit = defineEmits<{ 'update:modelValue': [value: string] }>()
const { t } = useI18n()
const fileInput = ref<HTMLInputElement>()
const importing = ref(false)
const preview = ref(false)
const error = ref('')
const importMessage = ref('')
const warning = ref('')
const archive = shallowRef<File | null>(null)
const documents = shallowRef<SiteArchiveDocument[]>([])
const selectedDocument = ref('')
const pageSelectId = useId()
let controller: AbortController | null = null
onBeforeUnmount(() => controller?.abort())
const validationError = computed(() => {
  const key = siteContentError(props.modelValue || '', props.kind)
  return key ? t(`siteContent.${key}`, { size: SITE_CONTENT_LIMITS[props.kind] / 1024 }) : ''
})
const faqs = computed(() => parseSiteFAQs(props.modelValue || ''))
const faqFooter = computed(() => siteFAQFooter(props.modelValue || ''))
function resetArchive() { archive.value = null; documents.value = []; selectedDocument.value = '' }
function clearDraft() { resetArchive(); warning.value = ''; importMessage.value = ''; error.value = ''; emit('update:modelValue', '') }
function showImportError(err: unknown) {
  const message = err instanceof Error ? err.message : ''
  if (['invalidFile', 'tooLarge', 'invalidText', 'invalidFaq', 'tooManyFaqs', 'zipTooLarge', 'rewriteFailed', 'needsZip', 'readFailed'].includes(message)) {
    error.value = t(`siteContent.${message}`, { size: SITE_CONTENT_LIMITS[props.kind] / 1024 })
  } else if ((err as { status?: number })?.status === 404) {
    error.value = t('siteContent.archiveBackendRequired')
  } else {
    error.value = extractApiErrorMessage(err, t('siteContent.readFailed'))
  }
}
function importWarnings(content: string) {
  const refs = siteArchiveReferences(content)
  warning.value = [refs.externalImages ? t('siteContent.externalImages') : '', refs.attachments ? t('siteContent.attachments') : ''].filter(Boolean).join(' ')
}
async function importSelectedPage() {
  const file = archive.value
  const document = documents.value.find(item => item.path === selectedDocument.value)
  if (!file || !document || importing.value) return
  error.value = ''; warning.value = ''; importing.value = true
  controller?.abort()
  const request = new AbortController()
  controller = request
  try {
    const source = prepareSiteImport(document.content, document.path, props.kind)
    const validation = siteContentError(source, props.kind)
    if (validation) throw new Error(validation)
    const refs = siteArchiveReferences(source)
    const result = await importSiteArchive(file, props.kind, { document: document.path, imageRefs: refs.images, signal: request.signal })
    if (request.signal.aborted) return
    const received = result.content ?? document.content
    const content = rewriteSiteArchiveImages(prepareSiteImport(received, document.path, props.kind), result.images || {})
    if (siteArchiveReferences(content).images.length) throw new Error('rewriteFailed')
    const rewrittenError = siteContentError(content, props.kind)
    if (rewrittenError) throw new Error(rewrittenError)
    emit('update:modelValue', content)
    preview.value = true
    importMessage.value = t('siteContent.archiveImported', { name: document.path, count: result.image_count })
    importWarnings(content)
    resetArchive()
  } catch (err) { if (!request.signal.aborted) showImportError(err) }
  finally { if (!request.signal.aborted) importing.value = false }
}
async function importFile(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  error.value = ''
  importMessage.value = ''
  warning.value = ''
  resetArchive()
  importing.value = true
  controller?.abort()
  const request = new AbortController()
  controller = request
  try {
    if (/\.zip$/i.test(file.name)) {
      if (file.size > MAX_SITE_ARCHIVE_BYTES) throw new Error('zipTooLarge')
      const result = await importSiteArchive(file, props.kind, { signal: request.signal })
      if (request.signal.aborted) return
      if (!result.documents?.length) throw new Error('readFailed')
      archive.value = file
      documents.value = result.documents
      selectedDocument.value = result.documents[0].path
      importing.value = false
      if (result.documents.length === 1) await importSelectedPage()
      return
    }
    const content = await readSiteContentFile(file, props.kind)
    if (request.signal.aborted) return
    if (siteArchiveReferences(content).images.length) throw new Error('needsZip')
    emit('update:modelValue', content)
    preview.value = true
    importMessage.value = t('siteContent.imported', { name: file.name })
    importWarnings(content)
  } catch (err) {
    if (!request.signal.aborted) showImportError(err)
  } finally {
    if (controller === request) importing.value = false
    input.value = ''
  }
}
</script>

<style scoped>
.content-editor { padding: 20px; border: 1px solid #d7e0eb; border-radius: 12px; background: #f8fafd; font-family: var(--experience-font, sans-serif); }
.dark .content-editor { background: #131f31; border-color: #34435a; }
.content-editor-heading { display: flex; align-items: flex-start; justify-content: space-between; flex-wrap: wrap; gap: 12px; }
.content-editor h3 { font-size: 15px; font-weight: 600; }
.content-editor-heading p, .content-editor-save-hint { margin-top: 6px; max-width: 70ch; font-size: 12px; line-height: 1.8; color: #65758a; }
.dark .content-editor-heading p, .dark .content-editor-save-hint { color: #a8b7ca; }
.content-editor-link { flex-shrink: 0; font-size: 12px; color: #376cbd; text-decoration: underline; text-underline-offset: 3px; }
.dark .content-editor-link { color: #aecbf5; }
.content-editor-tools { display: flex; align-items: center; flex-wrap: wrap; gap: 12px; margin: 18px 0 12px; }
.content-editor-tools > span { font-size: 12px; color: #7a879a; }
.content-editor-message { margin-bottom: 12px; font-size: 12px; }
.content-editor-warning { margin-bottom: 12px; font-size: 12px; line-height: 1.8; color: #946318; }
.dark .content-editor-warning { color: #e8c27c; }
.content-archive-picker { display: grid; gap: 10px; padding: 14px; margin-bottom: 14px; border: 1px solid #8aa4c640; border-radius: 8px; }
.content-archive-picker label { font-size: 13px; font-weight: 500; }
.content-archive-picker p { font-size: 12px; line-height: 1.7; }
.content-archive-picker > div { display: flex; align-items: center; gap: 15px; }
.content-editor-tabs { display: flex; gap: 5px; margin: 14px 0 10px; }
.content-editor-tabs button { padding: 5px 12px; border-radius: 6px; font-size: 12px; }
.content-editor-tabs button[aria-pressed='true'] { background: #dfeafa; color: #234d87; }
.dark .content-editor-tabs button[aria-pressed='true'] { background: #2a4162; color: #dfebff; }
.content-editor-input { width: 100%; font-family: ui-monospace, monospace; font-size: 13px; line-height: 1.7; resize: vertical; }
.content-editor-preview { padding: 20px; min-height: 180px; max-height: 500px; overflow: auto; background: #fff; border-radius: 8px; }
.dark .content-editor-preview { background: #0c1626; }
.content-editor-preview details + details { margin-top: 18px; }
.content-editor-preview summary { margin-bottom: 12px; font-weight: 600; cursor: pointer; }
.content-editor :is(button, a):focus-visible { outline: 2px solid #81a9e3; outline-offset: 3px; }
@media (max-width: 640px) { .content-editor { padding: 16px; } }
</style>
