import Link from 'next/link';
import { useEffect, useMemo, useRef, useState } from 'react';
import { buildPortalApiUrl, portalFetch } from './apiRuntime';
import AssistantAnswer from './AssistantAnswer';
import { asksHowThePortalWorks, chatHistory, findGuide, readReply, type AssistantRecord, type ChatMessage } from './assistantChat';
import type { SupportAction, SupportArticle } from './supportTypes';
import { nextTab } from './tabKeys';

type SupportTab = 'chat' | 'docs';

const SUPPORT_TABS: readonly SupportTab[] = ['chat', 'docs'];

interface SupportHubProps {
  open: boolean;
  initialTab: SupportTab;
  onClose: () => void;
  portalName: string;
  currentPath: string;
  currentTitle: string;
  articles: SupportArticle[];
  quickPrompts: string[];
  externalDocsHref?: string;
  escalationActions?: SupportAction[];
  apiUrl?: string;
  token?: string | null;
  seedQuestion?: string;
  onSeedConsumed?: () => void;
  analysisMode?: boolean;
  analysisContext?: string;
  /** The record open on the page, if there is one. */
  record?: AssistantRecord | null;
}

const RECORD_NAMES = { incident: 'this incident', change: 'this change', request: 'this request' };
// The model may take 12 seconds, and the records are read before that.
const ANSWER_TIMEOUT_MS = 25000;

function matchesRoute(article: SupportArticle, currentPath: string): boolean {
  return article.routePrefixes.some((prefix) => currentPath === prefix || currentPath.startsWith(`${prefix}/`) || currentPath.startsWith(prefix));
}

function greeting(record: AssistantRecord | null, analysisMode: boolean, analysisContext: string): string {
  if (analysisMode) {
    return `This is Cost analysis, not Help. Answers cite billed scope, period, source evidence, and stored calculations.${analysisContext ? ` ${analysisContext}` : ''} Refreshing the page does not pull newer provider billing.`;
  }
  if (record) return `Ask anything about ${RECORD_NAMES[record.kind]}. Answers use only records you can open, and link to each one.`;
  return 'Ask about an incident, a change or how the portal works. Answers use only records you can open.';
}

export default function SupportHub({
  open,
  initialTab,
  onClose,
  portalName,
  currentPath,
  currentTitle,
  articles,
  quickPrompts,
  externalDocsHref,
  escalationActions = [],
  apiUrl,
  token,
  seedQuestion,
  onSeedConsumed,
  analysisMode = false,
  analysisContext = '',
  record = null,
}: SupportHubProps) {
  const [activeTab, setActiveTab] = useState<SupportTab>(initialTab);
  // Arrow keys move between tabs, so focus stays on the tab instead of jumping into the panel.
  const keepTabFocusRef = useRef(false);
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [waiting, setWaiting] = useState(false);
  // Moves on whenever the conversation starts again, so a late answer to the old one is dropped.
  const conversationRef = useRef(0);
  const nextIdRef = useRef(1);
  const messagesRef = useRef<HTMLDivElement>(null);
  const [input, setInput] = useState('');
  const [docsQuery, setDocsQuery] = useState('');
  const [selectedCategory, setSelectedCategory] = useState('All');
  const closeButtonRef = useRef<HTMLButtonElement>(null);
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const docsSearchRef = useRef<HTMLInputElement>(null);
  const contextArticle = useMemo(() => articles.find((article) => matchesRoute(article, currentPath)) || null, [articles, currentPath]);

  useEffect(() => {
    setActiveTab(initialTab);
  }, [initialTab]);

  const startAgain = () => {
    conversationRef.current += 1;
    setMessages([]);
    setWaiting(false);
    setInput('');
  };

  // The conversation lasts while the panel is closed and opened again, and ends with the record or page it is about.
  const subject = `${currentPath}|${record ? `${record.kind}:${record.id}` : ''}|${analysisMode}|${analysisContext}`;
  useEffect(() => {
    startAgain();
  }, [subject]);

  useEffect(() => {
    if (!open) return;
    setDocsQuery('');
    setSelectedCategory('All');
  }, [open]);

  useEffect(() => {
    const box = messagesRef.current;
    if (box && messages.length > 0) box.scrollTop = box.scrollHeight;
  }, [messages, waiting]);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [open, onClose]);

  useEffect(() => {
    if (!open || typeof document === 'undefined') return;
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => {
      document.body.style.overflow = previousOverflow;
    };
  }, [open]);

  useEffect(() => {
    if (!open || typeof document === 'undefined') return;
    const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    return () => {
      previous?.focus();
    };
  }, [open]);

  useEffect(() => {
    if (!open) return;
    if (keepTabFocusRef.current) {
      keepTabFocusRef.current = false;
      return;
    }
    const nextFocus = activeTab === 'chat' ? textareaRef.current : docsSearchRef.current;
    const raf = window.requestAnimationFrame(() => {
      (nextFocus || closeButtonRef.current)?.focus();
    });
    return () => window.cancelAnimationFrame(raf);
  }, [open, activeTab]);

  const categories = useMemo(() => {
    const nextCategories = articles.reduce<string[]>((list, article) => {
      if (!list.includes(article.category)) list.push(article.category);
      return list;
    }, []);
    return ['All', ...nextCategories];
  }, [articles]);

  const filteredArticles = useMemo(() => {
    const normalized = docsQuery.trim().toLowerCase();
    const withContextFirst = contextArticle
      ? [contextArticle, ...articles.filter((article) => article.id !== contextArticle.id)]
      : articles;
    const categoryFiltered = selectedCategory === 'All'
      ? withContextFirst
      : withContextFirst.filter((article) => article.category === selectedCategory);
    if (!normalized) return categoryFiltered;
    return categoryFiltered.filter((article) =>
      article.title.toLowerCase().includes(normalized) ||
      article.summary.toLowerCase().includes(normalized) ||
      article.content.toLowerCase().includes(normalized) ||
      article.keywords.some((keyword) => keyword.toLowerCase().includes(normalized))
    );
  }, [articles, contextArticle, docsQuery, selectedCategory]);

  useEffect(() => {
    if (!open || !seedQuestion) return;
    setInput(seedQuestion);
  }, [open, seedQuestion]);

  if (!open) return null;

  const add = (message: Omit<ChatMessage, 'id'>) => {
    const id = nextIdRef.current;
    nextIdRef.current += 1;
    setMessages((current) => [...current, { ...message, id }]);
  };

  const ask = async (seed?: string, options: { again?: boolean } = {}) => {
    const question = (seed ?? input).trim();
    if (!question || waiting) return;
    onSeedConsumed?.();
    const history = chatHistory(messages);
    if (!options.again) add({ question });
    setInput('');
    const guide = findGuide(question, articles);
    if (guide && !record && !analysisMode && asksHowThePortalWorks(question)) {
      add({ guide });
      return;
    }
    if (!apiUrl || !token) {
      add({ failed: { question, reason: 'Your session has ended. Sign in again to ask.' } });
      return;
    }
    const conversation = conversationRef.current;
    setWaiting(true);
    let answer: Omit<ChatMessage, 'id'>;
    try {
      const response = await portalFetch(buildPortalApiUrl(apiUrl, '/api/copilot'), {
        method: 'POST',
        token,
        timeoutMs: ANSWER_TIMEOUT_MS,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          query: question,
          path: currentPath,
          title: currentTitle,
          portal: portalName,
          record,
          history: options.again ? history.slice(0, -1) : history,
          context: { article: contextArticle?.title, cost_analysis: analysisMode, cost_context: analysisContext },
        }),
      });
      const body = (await response.json().catch(() => null)) as { error?: string } | null;
      if (response.ok && body) {
        const reply = readReply(body);
        answer = reply.mode === 'none' && guide ? { reply, guide } : { reply };
      } else if (response.status === 401) {
        answer = { failed: { question, reason: 'Your session has ended. Sign in again to ask.' } };
      } else {
        answer = { failed: { question, reason: response.status === 400 && body?.error ? body.error : 'The assistant could not answer. Nothing was changed.' } };
      }
    } catch {
      answer = { failed: { question, reason: 'The assistant could not be reached. Check your connection.' } };
    }
    if (conversation !== conversationRef.current) return;
    setWaiting(false);
    add(answer);
  };

  const rate = async (answerId: number, rating: string, reason = '') => {
    try {
      const response = await portalFetch(buildPortalApiUrl(apiUrl || '', '/api/copilot/feedback'), {
        method: 'POST',
        token,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ answer_id: answerId, rating, reason }),
      });
      return response.ok;
    } catch {
      return false;
    }
  };

  const openRecord = messages.reduce((found, message) => message.reply?.record || found, null as NonNullable<ChatMessage['reply']>['record']);
  const title = analysisMode ? 'Cost analysis assistant' : record ? `Ask about ${openRecord?.number || RECORD_NAMES[record.kind]}` : `${portalName} assistant`;
  const subtitle = analysisMode ? 'Billed scope, period, source evidence, and stored calculations.' : (record && openRecord?.title) || 'Every statement links to the record it came from.';

  return (
    <>
      <div className="portal-assistant-overlay portal-assistant-overlay--open" onClick={onClose} />
      <aside className="portal-assistant portal-assistant--open" role="dialog" aria-modal="true" aria-labelledby="portal-assistant-title">
        <div className="portal-assistant__header">
          <div>
            <h2 id="portal-assistant-title" className="portal-assistant__title">{title}</h2>
            <p className="portal-assistant__subtitle">{subtitle}</p>
          </div>
          <button ref={closeButtonRef} type="button" className="portal-assistant__close" onClick={onClose}>Close</button>
        </div>
        <div className="portal-assistant__tabs" role="tablist" aria-label="Assistant tabs">
          {SUPPORT_TABS.map((tab) => (
            <button
              key={tab}
              type="button"
              role="tab"
              id={`portal-assistant-tab-${tab}`}
              aria-selected={activeTab === tab}
              aria-controls={activeTab === tab ? `portal-assistant-panel-${tab}` : undefined}
              tabIndex={activeTab === tab ? 0 : -1}
              className={`portal-assistant__tab ${activeTab === tab ? 'portal-assistant__tab--active' : ''}`}
              onClick={() => setActiveTab(tab)}
              onKeyDown={(event) => {
                const next = nextTab(SUPPORT_TABS, tab, event.key);
                if (!next) return;
                event.preventDefault();
                keepTabFocusRef.current = next !== activeTab;
                setActiveTab(next);
                document.getElementById(`portal-assistant-tab-${next}`)?.focus();
              }}
            >
              {tab === 'docs' ? 'Help' : analysisMode ? 'Cost analysis' : 'Ask'}
            </button>
          ))}
        </div>
        {activeTab === 'chat' ? (
          <div role="tabpanel" id="portal-assistant-panel-chat" aria-labelledby="portal-assistant-tab-chat" className="portal-assistant__body portal-assistant__body--chat">
            <div ref={messagesRef} className="portal-assistant__messages" role="log" aria-label="Conversation" tabIndex={0}>
              {messages.length === 0 ? (
                <>
                  <p className="portal-assistant__hint">{greeting(record, analysisMode, analysisContext)}</p>
                  <div className="portal-assistant__prompts">
                    {quickPrompts.map((prompt) => (
                      <button key={prompt} type="button" className="portal-assistant__prompt-chip" onClick={() => void ask(prompt)}>
                        {prompt}
                      </button>
                    ))}
                  </div>
                </>
              ) : null}
              {messages.map((message) => (
                <div key={message.id} className={`portal-assistant__message portal-assistant__message--${message.question ? 'user' : 'assistant'}`}>
                  {message.question}
                  {message.reply && !message.guide ? (
                    <AssistantAnswer reply={message.reply} onOpen={onClose} onRate={(rating, reason) => rate(message.reply?.answerId || 0, rating, reason)} />
                  ) : null}
                  {message.guide ? (
                    <div className="assistant-answer">
                      <p className="assistant-answer__notice">From the help guides, not from your records.</p>
                      <strong>{message.guide.title}</strong>
                      <p>{message.guide.content}</p>
                      <div className="portal-assistant__actions">
                        {message.guide.actions.map((action) =>
                          action.href ? (
                            <Link key={action.label} href={action.href} className="portal-assistant__link" onClick={onClose}>
                              {action.label}
                            </Link>
                          ) : null,
                        )}
                      </div>
                    </div>
                  ) : null}
                  {message.failed ? (
                    <div className="assistant-answer" role="alert">
                      <p>{message.failed.reason}</p>
                      <div className="portal-assistant__actions">
                        <button
                          type="button"
                          className="portal-assistant__link"
                          disabled={waiting}
                          onClick={() => {
                            setMessages((current) => current.filter((item) => item.id !== message.id));
                            void ask(message.failed?.question, { again: true });
                          }}
                        >
                          Try again
                        </button>
                      </div>
                    </div>
                  ) : null}
                </div>
              ))}
              {waiting ? <p className="portal-assistant__hint">Reading the records…</p> : null}
            </div>
            <div className="portal-assistant__composer">
              <textarea
                aria-label="Your question"
                ref={textareaRef}
                className="portal-assistant__textarea"
                value={input}
                maxLength={2000}
                onChange={(event) => setInput(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key === 'Enter' && !event.shiftKey) {
                    event.preventDefault();
                    void ask();
                  }
                }}
                placeholder={messages.length > 0 ? 'Ask a follow-up' : 'Ask a question'}
                rows={2}
              />
              <div className="portal-assistant__composer-actions">
                <button type="button" className="portal-assistant__ghost" disabled={messages.length === 0} onClick={startAgain}>Start again</button>
                <button type="button" className="portal-assistant__send" disabled={waiting || !input.trim()} onClick={() => void ask()}>Send</button>
              </div>
            </div>
            {escalationActions.length > 0 ? (
              <p className="portal-assistant__escalation">
                Need a person?{' '}
                {escalationActions.map((action) =>
                  action.href ? <Link key={action.label} href={action.href} onClick={onClose}>{action.label}</Link>
                  : action.externalHref ? <a key={action.label} href={action.externalHref} target="_blank" rel="noreferrer">{action.label}</a>
                  : null,
                )}
              </p>
            ) : null}
          </div>
        ) : (
          <div role="tabpanel" id="portal-assistant-panel-docs" aria-labelledby="portal-assistant-tab-docs" className="portal-assistant__body portal-assistant__body--docs">
            <div className="portal-assistant__docs-toolbar">
              <input aria-label="Search help articles" ref={docsSearchRef} type="search" className="portal-assistant__docs-search" value={docsQuery} onChange={(event) => setDocsQuery(event.target.value)} placeholder="Search guides, workflows, and page help" />
              {externalDocsHref ? <a href={externalDocsHref} className="portal-assistant__link" target="_blank" rel="noreferrer">Open full docs</a> : null}
            </div>
            {contextArticle ? (
              <div className="portal-assistant__recommended">
                <span className="portal-assistant__recommended-badge">Recommended for this page</span>
                <h3>{contextArticle.title}</h3>
                <p>{contextArticle.summary}</p>
              </div>
            ) : null}
            <div className="portal-assistant__category-bar">
              {categories.map((category) => (
                <button
                  key={category}
                  type="button"
                  className={`portal-assistant__category-chip ${selectedCategory === category ? 'portal-assistant__category-chip--active' : ''}`}
                  onClick={() => setSelectedCategory(category)}
                >
                  {category}
                </button>
              ))}
            </div>
            <div className="portal-assistant__docs-list">
              {filteredArticles.length === 0 ? (
                <div className="portal-assistant__empty">
                  <strong className="portal-assistant__empty-title">No documentation match yet</strong>
                  <p className="portal-assistant__empty-copy">Try a broader search like request, incident, team, template, or project. You can also reset the search, switch categories, and use the recommended guide for this page.</p>
                  <div className="portal-assistant__actions">
                    <button type="button" className="portal-assistant__ghost" onClick={() => setDocsQuery('')}>Reset search</button>
                    {selectedCategory !== 'All' ? <button type="button" className="portal-assistant__ghost" onClick={() => setSelectedCategory('All')}>Show all categories</button> : null}
                  </div>
                </div>
              ) : filteredArticles.map((article) => (
                <article key={article.id} className="portal-assistant__article">
                  <div className="portal-assistant__article-head">
                    <div className="portal-assistant__article-title-wrap">
                      <h3 className="portal-assistant__article-title">{article.title}</h3>
                      <span className="portal-assistant__article-category">{article.category}</span>
                    </div>
                    {matchesRoute(article, currentPath) ? <span className="portal-assistant__article-tag">Current area</span> : null}
                  </div>
                  <p className="portal-assistant__article-summary">{article.summary}</p>
                  <p className="portal-assistant__article-content">{article.content}</p>
                  <div className="portal-assistant__actions">
                    {article.actions.map((action) => (
                      action.href ? <Link key={`${article.id}-${action.label}`} href={action.href} className="portal-assistant__link" onClick={onClose}>{action.label}</Link>
                      : action.externalHref ? <a key={`${article.id}-${action.label}`} href={action.externalHref} className="portal-assistant__link" target="_blank" rel="noreferrer">{action.label}</a>
                      : null
                    ))}
                  </div>
                </article>
              ))}
            </div>
          </div>
        )}
      </aside>
    </>
  );
}
