# RAG benchmarks

gosidian can answer questions on a project's documents: pipelines convert
the files and cut them into chunks, the database plugin stores and searches
the chunks, a reranker reorders them and a local model writes the answer,
which the chat plugin serves ([Bots](chat.md), [Pipelines](pipelines.md),
[Plugins](plugins.md)). Every default in that chain was picked with a
benchmark in the maintainers' lab. This page gives the results, with the
configuration and the hardware that produced them, so that whoever installs
gosidian knows what to expect, on what hardware, and why the defaults are
what they are.

It has two parts:

1. **Reference results** — the configuration in use, measured from the
   question to the judged answer: on a public corpus anyone can run again
   (ViDoRe V3) and on three private ones.
2. **The benchmarks behind the choices** — one per step of the pipeline:
   the alternatives tried, the numbers, the choice and its date. A benchmark
   stays here when a later one changes the choice.

The data is in [`bench/results/`](../bench/results/), one `rag-*.json` file
per benchmark or configuration: versions, hardware, settings, numbers and
date. The tables below are written from those files by
`python3 bench/rag/render.py`; a table edited by hand is overwritten at the
next run.

## Read this first

- **The judges are models, not people.** Answers are scored by two local
  models, once by a hosted one as well; the image descriptions were judged,
  and the reference pages of the conversion benchmark transcribed, by
  Claude. Judges have noise and preferences of their own. Where it could be
  checked they agree with each other, but agreement is not correctness.
- **The numbers hold for that corpus and those questions.** Another corpus,
  other questions, other users would move them. Read them for the order of
  magnitude and for the direction of a choice, not as a promise.
- **One corpus is public, the others are private.** ViDoRe V3 is public
  (CC-BY 4.0) and its run can be repeated with the tools in
  [`bench/rag/vidore/`](../bench/rag/vidore/). The other corpora belong to
  people who use gosidian and have not given permission to publish them, so
  they are described only by statistics: no names, no file names, no
  example of a question or an answer. Pages carry neutral codes (B-07,
  C-03).
- **One run per configuration.** On 120 questions, a tenth or two of a
  point, or a couple of percentage points, is within the noise (2-4
  questions).
- **One consumer GPU.** Every model runs on a 16 GB card. A larger card
  runs the same models faster and opens larger ones; the choices made to
  fit in 16 GB are marked as such.

## Setup

### Hardware

| Host | Hardware | Runs |
|---|---|---|
| GPU host | NVIDIA GeForce RTX 4060 Ti 16 GB; AMD Ryzen 7 5700G (8 cores, 16 threads); 64 GB | every model: embeddings, reranker, answers, judges, image descriptions, OCR models. Everything stays in the 16 GB of VRAM, nothing is offloaded to the CPU |
| CPU host | AMD Ryzen 7 5700G (8 cores, 16 threads); 32 GB | gosidian, the plugins, Qdrant and PostgreSQL, the converters that run on the CPU (in containers limited to 6 CPUs) |

### Software

- **gosidian**: development builds later released as v2.89.0 to v2.94.0;
  each benchmark names its own. v2.99.0 when this page was last updated;
  scope C ran on a development build released as v2.99.0, which brought
  the two rules of the cut it measures.
- **Plugins**: database 0.5.0 (search, exact search, `ef`, reranker),
  docling 0.4.0 and 0.5.0, claude 0.1.0. The chat plugin serves the bot
  but takes no part in the measures: the benchmarks call the answer
  pipeline directly. ocr 0.1.0 (2026-10-18) converts scans and hard PDFs
  with MinerU2.5. The releases since leave the defaults as they are:
  docling 0.5.1 to 0.5.3 (LibreOffice 26.8, the MCP SDK 2, docling
  2.133.0; [what changes](#document-converter-2026-10-17)), claude 0.1.1
  and chat 0.4.1 (dependencies). The benchmarks of 2026-11-20 ran on the
  code of v2.170.0 with database 0.6.3 and ocr 0.1.2; ocr 0.2.0 brought
  what they found ([ViDoRe from the images](#vidore-v3-from-the-images-of-its-pages-2026-11-20)).
- **Engines on the GPU host**: Ollama 0.40.3 (0.40.2 for the embedding
  benchmark); llama.cpp b11540 (`llama-server --reranking`, next to
  Ollama); vLLM 0.31.0, run instead of Ollama for the image descriptions
  and the OCR models.
- **Stores**: Qdrant 1.19.1; PostgreSQL 18 with pgvector 0.8.6.

### Corpora

| Corpus | What | Size | Questions |
|---|---|---|---|
| ViDoRe V3 | public (CC-BY 4.0): eight corpora of professional documents, reports, financial statements, manuals, lecture notes ([paper](https://arxiv.org/abs/2601.08620)) | 189 documents in English and French, 19,252 pages (264 without text), the dataset's OCR markdown per page; 67,134 paragraphs | 14,514 questions checked by hand, 2,419 asked in English, French, Spanish, German, Italian and Portuguese; answers on 1,200 of them |
| scope A | the wiki of a management software (Italian, screenshots), a markdown export | 262 articles; 16,875 images (15,044 screenshots, 1,808 icons); 12,010 sections and 62,357 paragraphs (median 255 characters) | 388 precise: generated by a local model from single passages, each anchored to a document and a section, reviewed by two other local models (391 approved of 500). 229 broad: one per document, from its broadest part (229 approved of 259). Revised by hand on 2026-11-20: 27 precise questions that did not say which function they asked about now say it, 4 corrected, 1 dropped (387 precise with a document) |
| scope B | security procedures of a manufacturing company (PDF, scans, Office) | 41 documents: text and scanned PDFs, Word, Excel, slide decks of training courses with speaker notes; 1,115 paragraphs | 119: 59 written by Claude Sonnet from the documents, 40 from the quizzes of the training courses, 20 with no answer in the documents |
| scope C | machine manuals (Word, many languages and scripts) | about 500 Word files (.doc, .docx) in Italian, English, Chinese, Arabic, Russian, Greek and Korean; one family of machines imported: 97 files, 29 documents (7 models, 8 languages, up to 4 revisions each); 7,507 paragraphs; 2,360 images (940 icons) | 277 written by Claude Sonnet: 30 (20 precise, 10 broad) from the Italian manual of one model, translated into six languages; 24 on revisions, 24 on data that differ between models, 10 in a language without manuals, 10 on the whole family. 20 on the figures, written by Claude Opus from the images |
| scope D | operating procedures of a machine maker (Italian) | 47 chunks | 141 written by a model (embedding benchmark only) |
| Belebele `ita_Latn` | public, CC BY-SA 4.0: the Italian BelebeleRetrieval task of MTEB | 488 passages | 900 |

A precise question asks for a fact that sits in one passage; a broad one
needs a part of a document, several paragraphs or sections.

### How answers are judged

A judge reads the question, the expected answer, the bot's answer and the
sources the bot was given (up to 18,000 characters), and gives a score from
−10 to +10 with a reason. Three rules: "I don't know" scores 0; what the
bot takes from its sources is not invented; leaving something out is not an
error. An answer is **good** at 7 or more and **wrong** below 0; the score
of a configuration is the mean of the judges. The judges are `gemma4:12b`
and `qwen3:14b` (Ollama, Q4_K_M, 12,288 tokens of context).

A first version of the judge saw only the expected passage: it gave −5 to
−10 to an honest "I don't know", counted as invented what the bot took from
another source and punished incomplete broad answers as wrong. It was
replaced before the comparisons below.

### How search is measured

- **doc@k** — share of questions whose document is among the first *k*
  chunks; **sec@k** — the same for the question's section (the section
  itself, one of its paragraphs or a subsection);
- **MRR** — mean of 1/rank of the first right document or section;
- **recall** — recall@10 of the index (HNSW) against the exact search of
  the same collection: what the index loses;
- **ms** — milliseconds of the store per question; embedding the question
  adds 40-70 ms;
- **NDCG@10 per page** (ViDoRe) — the chunks found become pages, in the
  order each page first appears, and the first ten are scored against the
  dataset's relevant pages with their graded relevance (1 or 2), as the
  paper does; **recall@10** and **MRR@10** of the relevant pages likewise.

## Part 1 — Reference results

### Public corpus: ViDoRe V3 (2026-10-20)

[ViDoRe V3](https://arxiv.org/abs/2601.08620) is a benchmark of
professional documents (reports, financial statements, manuals, lecture
notes, regulations) with questions and answers checked by hand. Its eight
public corpora: 189 documents in English and French, 19,252 pages, 14,514
questions (2,419 asked in six languages each). The reference
configuration, as for the private corpora, with the text of each page as
the dataset gives it. The tools, the pipelines and how to run them again
are in [`bench/rag/vidore/`](../bench/rag/vidore/).

<!-- rag-table src="rag-2026-10-20-vidore-v3" rows="config" cols="setting=Setting;value=Value" -->
| Setting | Value |
|---|---|
| Documents | the dataset's markdown of each page (the benchmark authors' OCR), one note per document, a section per page; the page's lines joined into paragraphs of at least 600 characters |
| Indexes | paragraphs (note.sections, levels paragraph); whole pages (levels section, max_chars 20,000) |
| Embedding, store | Qwen3-Embedding-8B (Ollama, Q4_K_M) cut to 2048 numbers; Qdrant 1.19.1, HNSW, ef 128 |
| Search | filtered by corpus; paragraphs k 40 and 40 candidates, pages k 20 and 20 candidates; the chunks become pages in the order each first appears |
| Reranker | bge-reranker-v2-m3 Q8_0 on llama-server, max_chars 4000 |
| Answer | the reference configuration: 20 candidates, k 5 paragraphs, the page of each as context (budget 24,000 characters), gemma4:12b with 12,288 tokens, max_tokens 1000, the answer in the question's language |
| Judges | gemma4:12b and qwen3:14b, the rules of this page |
| Versions | gosidian v2.99.1, database plugin 0.5.0; Ollama 0.40.3, llama.cpp b11540, Qdrant 1.19.1 |
| Hardware | as scope A |
<!-- /rag-table -->

<!-- rag-table src="rag-2026-10-20-vidore-v3" rows="results.summary" cols="measure=Measure;value=Value;note=Note" -->
| Measure | Value | Note |
|---|---|---|
| Search, paragraphs: NDCG@10 cosine / with the reranker | 52.7 / 53.4 | the page of each paragraph; recall@10 58.4 / 58.6, MRR@10 63.6 / 63.7; 14,514 questions |
| Search, whole pages: NDCG@10 cosine / with the reranker | 51.9 / 51.6 | the paper's set-up; the paper's Qwen3-Embedding-8B 51.1, Jina-v4 with zerank-2 63.8 (mean of the 8 public corpora) |
| Answers: score (2 local judges) | 5.24 | gemma4 5.28, qwen3 5.21; 1,200 answers (200 questions in 6 languages) |
| Answers: good / wrong / not found | 57% / 16% / 9% | something invented in 13%; the judges 1.95 points apart on average |
| Time per answer, one at a time | 5.5 s median, 9.4 s p95 | 100 answers, from the question to the answer note; the longest 12.6 s |
| Indexing | 18,988 pages, 67,134 paragraphs | about 3 h 30 min on the GPU host, 5-9 chunks a second; 264 pages without text in the dataset |
<!-- /rag-table -->

Search, NDCG@10 per page on every question, against the paper's textual
retrievers (its tables 1 and 2):

<!-- rag-table src="rag-2026-10-20-vidore-v3" rows="results.search" cols="corpus=Corpus;questions:int=Questions;par_cos:.1f=Paragraphs;par_rr:.1f=+ reranker;page_cos:.1f=Pages;page_rr:.1f=+ reranker;paper_qwen:.1f=Paper, Qwen3-8B;paper_rerank:.1f=Paper, Jina-v4 + zerank-2" -->
| Corpus | Questions | Paragraphs | + reranker | Pages | + reranker | Paper, Qwen3-8B | Paper, Jina-v4 + zerank-2 |
|---|---|---|---|---|---|---|---|
| computer_science | 1,290 | 75.3 | 70.8 | 72.1 | 68.3 | 71.7 | 82.1 |
| energy | 1,848 | 60.8 | 62.1 | 58.7 | 60.3 | 58.9 | 71.5 |
| pharmaceuticals | 2,184 | 61.4 | 61.6 | 61.6 | 62.1 | 59.2 | 66.2 |
| hr | 1,908 | 54.2 | 57.3 | 51.4 | 52.2 | 47.6 | 66.5 |
| finance_en | 1,854 | 50.2 | 50.8 | 52.2 | 50.3 | 49.4 | 69.2 |
| physics | 1,812 | 46.9 | 45.8 | 46.3 | 45.5 | 45.6 | 48.2 |
| industrial | 1,698 | 43.2 | 46.2 | 40.0 | 39.3 | 40.4 | 53.2 |
| finance_fr | 1,920 | 34.5 | 36.2 | 36.7 | 37.2 | 35.8 | 53.7 |
| **mean of the 8** | 14,514 | 52.7 | 53.4 | 51.9 | 51.6 | 51.1 | 63.8 |
<!-- /rag-table -->

Answers, on 25 questions per corpus in their six languages:

<!-- rag-table src="rag-2026-10-20-vidore-v3" rows="results.answers" cols="corpus=Corpus;answers:int=Answers;score:.2f=Score;score_gemma:.2f=gemma4;score_qwen:.2f=qwen3;good:%=Good;wrong:%=Wrong;not_found:%=Not found;judges_gap:.2f=Judges apart" -->
| Corpus | Answers | Score | gemma4 | qwen3 | Good | Wrong | Not found | Judges apart |
|---|---|---|---|---|---|---|---|---|
| computer_science | 150 | 7.87 | 7.86 | 7.87 | 79% | 2% | 8% | 0.89 |
| energy | 150 | 5.62 | 6.33 | 4.91 | 64% | 15% | 10% | 2.33 |
| pharmaceuticals | 150 | 4.61 | 4.30 | 4.93 | 53% | 23% | 3% | 1.77 |
| hr | 150 | 5.70 | 5.41 | 6.00 | 59% | 13% | 8% | 2.07 |
| finance_en | 150 | 5.26 | 5.09 | 5.43 | 63% | 21% | 7% | 1.93 |
| physics | 150 | 6.27 | 7.01 | 5.54 | 56% | 9% | 5% | 2.29 |
| industrial | 150 | 4.46 | 4.29 | 4.64 | 45% | 13% | 15% | 1.83 |
| finance_fr | 150 | 2.15 | 1.97 | 2.33 | 35% | 33% | 13% | 2.45 |
| **all** | 1,200 | 5.24 | 5.28 | 5.21 | 57% | 16% | 9% | 1.95 |
<!-- /rag-table -->

By the language of the question:

<!-- rag-table src="rag-2026-10-20-vidore-v3" rows="results.by_language" cols="language=Language;par_cos:.1f=Search, paragraphs;page_cos:.1f=Search, pages;answer_score:.2f=Answers;answer_good:%=Good" -->
| Language | Search, paragraphs | Search, pages | Answers | Good |
|---|---|---|---|---|
| English | 54.6 | 53.6 | 5.01 | 54% |
| French | 52.7 | 51.9 | 5.40 | 57% |
| Spanish | 52.7 | 51.9 | 5.31 | 57% |
| German | 51.5 | 50.6 | 5.03 | 57% |
| Italian | 52.3 | 51.7 | 5.47 | 60% |
| Portuguese | 52.3 | 51.6 | 5.24 | 55% |
<!-- /rag-table -->

By the kind of question (the dataset's types; a question may have more than one):

<!-- rag-table src="rag-2026-10-20-vidore-v3" rows="results.by_type" cols="type=Type;questions:int=Questions;par_cos:.1f=Search, paragraphs;page_cos:.1f=Search, pages;answers:int=Answers;score:.2f=Score;good:%=Good;wrong:%=Wrong" -->
| Type | Questions | Search, paragraphs | Search, pages | Answers | Score | Good | Wrong |
|---|---|---|---|---|---|---|---|
| boolean | 1,632 | 61.1 | 59.5 | 102 | 4.43 | 57% | 24% |
| numerical | 3,054 | 59.0 | 58.2 | 258 | 3.68 | 52% | 26% |
| extractive | 5,184 | 57.2 | 54.9 | 498 | 4.68 | 55% | 20% |
| compare-contrast | 2,598 | 55.5 | 56.5 | 204 | 6.55 | 64% | 8% |
| enumerative | 2,202 | 52.2 | 51.0 | 174 | 4.84 | 49% | 21% |
| multi-hop | 1,218 | 47.1 | 47.2 | 96 | 6.31 | 62% | 3% |
| open-ended | 4,410 | 44.1 | 44.8 | 354 | 5.69 | 56% | 11% |
<!-- /rag-table -->

By what the relevant pages hold (a question may count under more than one):

<!-- rag-table src="rag-2026-10-20-vidore-v3" rows="results.by_content" cols="content=Content;questions:int=Questions;par_cos:.1f=Search, paragraphs;page_cos:.1f=Search, pages" -->
| Content | Questions | Search, paragraphs | Search, pages |
|---|---|---|---|
| Text | 13,344 | 52.8 | 51.7 |
| Chart | 2,046 | 51.8 | 52.3 |
| Infographic | 2,346 | 47.3 | 48.4 |
| Table | 5,388 | 47.2 | 48.1 |
| Other | 360 | 45.8 | 44.7 |
| Mixed | 1,164 | 45.1 | 45.2 |
| Image | 1,110 | 44.4 | 44.6 |
<!-- /rag-table -->

- **The embedding search is level with the paper's.** On whole pages, the
  paper's set-up, our Qwen3-Embedding-8B (quantized, cut to 2048 numbers)
  scores 51.9 against the paper's 51.1 for the same model; paragraphs
  found and gathered by page add a little, 52.7.
- **Our reranker does not help here.** bge-reranker-v2-m3 adds 0.7 points
  on paragraphs and takes off 0.3 on pages, and loses 4 points on
  computer science; in the paper the zerank-2 reranker adds 13. On these
  long OCR'd reports and manuals it is the weak link of the pipeline, while
  on scope A it decided the choice ([reranker](#reranker-2026-10-15)).
  Measured on 2026-11-20, Qwen3-Reranker-4B adds 7.5 points on whole pages
  ([a reranker for long pages](#a-reranker-for-long-pages-2026-11-20)).
- **Numbers are the hard part.** The search finds the pages of numerical
  questions better than most (59.0), but their answers score lowest (3.68,
  wrong in a quarter): the number is on the page and gets misread. Pages
  of tables and images are also found less well (47.2 and 44.4 against
  52.8 for text). The dataset's page text is OCR in which a chart is a row
  of labels and a table loses its columns. The French financial
  statements score lowest of all, in the search and in the answers.
- **The six languages of the questions are close**, in the search and in
  the answers: the cross-language search of the embedding model holds.
- **The paper's end-to-end figure is not the same measure.** Gemini 3 Pro
  with the text context of Jina-v4 and zerank-2 answers 64.9% of the
  questions right according to another model's yes or no; here a local
  12B model gives 57% of answers scored 7 or more by two local judges.
- **Our own cut.** The dataset's page text has no blank lines; to cut it
  in paragraphs, `convert.py` joins the lines of a page into paragraphs of
  at least 600 characters. The paper found that cutting within a page did
  not help its retrievers; here it adds less than a point.

### Scope A (2026-10-16)

The configuration in use at the end of the answers benchmark, and what it
gives:

<!-- rag-table src="rag-2026-10-16-reference-a" rows="config" cols="setting=Setting;value=Value" -->
| Setting | Value |
|---|---|
| Documents | a markdown export of a wiki, imported as it is (in.import) |
| Image descriptions | screenshots: Qwen3-VL-8B-Instruct FP8 on vLLM, at least 1 MP; icons: Gemma 4 12B QAT w4a16, prompt v3; the text of each image in place in the chunk |
| Cut | note.sections, paragraphs only; sections kept as parents and paths |
| Embedding | Qwen3-Embedding-8B (Ollama, Q4_K_M), official instruction, cut to 2048 numbers; queries through a 512-token-context id of the same weights |
| Store | Qdrant 1.19.1, HNSW with ef 128, payload indexes on the version fields |
| Reranker | bge-reranker-v2-m3 Q8_0 on llama-server, 20 candidates, max_chars 4000, without the title |
| Context | k 5 paragraphs; each brings its whole section, up to 24,000 characters; images of the sources placed in the answer |
| Answer model | gemma4:12b (Ollama, Q4_K_M), context 12,288 tokens, max_tokens 1000, no reranker threshold |
| Judges | gemma4:12b and qwen3:14b (Ollama, Q4_K_M, context 12,288) |
| Versions | gosidian v2.94.0 (development build), database plugin 0.5.0; Ollama 0.40.3, llama.cpp b11540, vLLM 0.31.0 |
| Hardware | one RTX 4060 Ti 16 GB for every model; AMD Ryzen 7 5700G for gosidian and the stores |
<!-- /rag-table -->

<!-- rag-table src="rag-2026-10-16-reference-a" rows="results" cols="measure=Measure;value=Value;note=Note" -->
| Measure | Value | Note |
|---|---|---|
| Answers: score (2 judges, -10 to +10) | 8.17 | gemma4 8.21, qwen3 8.13; 120 questions |
| Answers: good / wrong / invented | 83% / 3% / 0% | good: 7 or more; wrong: below 0 |
| Answers: precise / broad / out of scope | 7.72 / 7.93 / 10 | out of scope: "I don't know" on all 20 |
| Sources: expected document given / citations right | 91% / 77% | precise and broad questions |
| Search, precise: doc@1 / doc@10 / sec@1 / MRR doc | 0.747 / 0.915 / 0.634 / 0.814 | 388 questions, with the reranker |
| Search, broad: doc@1 / doc@10 / sec@1 / MRR doc | 0.782 / 0.978 / 0.588 / 0.862 | 229 questions, with the reranker |
| Index recall@10 against exact search | 0.989 precise, 0.999 broad | Qdrant, ef 128 |
| Time per answer, one at a time | 5.8 s median (3.4-13.1) | section context without images, 10 questions; 2,066 prompt tokens in the median |
| Time per step | query embedding 40-70 ms, search about 1 ms, reranker 126 ms | reranker in batches of 32 questions |
| VRAM | 14.8 of 16.4 GB | answer model, query embedding and reranker loaded together |
<!-- /rag-table -->

- The answer figures are the variant "section + images" of the
  [answers benchmark](#the-answer-context-k-and-model-2026-10-16). The
  same configuration with a prompt that puts each image under its step
  scored 8.08: within the noise.
- The three models that answer a message (answer model, question
  embedding, reranker) stay loaded together. With a larger answer model
  Ollama swaps models at every message and an answer takes three times as
  long.
- Through the chat plugin, with the scopes of the bot as filters, spot
  checks answered in 3.9-6.4 s.

### Scope A, on the bench revised (2026-11-20)

The same configuration measured again after a revision of the questions
by hand. Of the precise questions the search missed, 27 did not say which
function of the software they asked about (generated from one passage,
they had lost its context): they now say it. Four others were corrected
(a question read the wrong way round, an expected answer that named a
paragraph of the manual) and one, about the manual rather than the
software, was dropped. The wiki had been imported again in the meantime,
with its versions.

<!-- rag-table src="rag-2026-11-20-reference-a" rows="config" cols="setting=Setting;value=Value" -->
| Setting | Value |
|---|---|
| Configuration | the reference of 2026-10-16, unchanged: section as context, images in place, k 5, 20 candidates for bge-reranker-v2-m3, gemma4:12b with 12,288 tokens |
| Collection | the paragraphs at 2048 numbers, the active ones of 85,284 (the wiki imported again since, with its versions) |
| Versions | the code of gosidian v2.170.0, database plugin 0.6.3; Ollama 0.40.3, llama.cpp b11540, Qdrant 1.19.1 |
| Hardware | as on 2026-10-16 |
<!-- /rag-table -->

<!-- rag-table src="rag-2026-11-20-reference-a" rows="results" cols="measure=Measure;value=Value;note=Note" -->
| Measure | Value | Note |
|---|---|---|
| Answers: score (2 judges, -10 to +10) | 8.40 | gemma4 8.51, qwen3 8.29; 119 questions |
| Answers: good / wrong / invented | 84% / 3% / 0% | good: 7 or more; wrong: below 0 |
| Answers: precise / broad / out of scope | 8.26 / 7.80 / 10 | out of scope: "I don't know" on all 20 |
| Sources: expected document given / citations right | 97% / 80% | precise and broad questions |
| Search, precise: doc@1 / doc@10 / sec@1 / MRR doc | 0.804 / 0.982 / 0.681 / 0.874 | 387 questions, with the reranker |
| Search, broad: doc@1 / doc@10 / sec@1 / MRR doc | 0.799 / 0.978 / 0.606 / 0.871 | 229 questions, with the reranker |
| Index recall@10 against exact search | 0.995 precise, 0.997 broad | Qdrant, ef 128 |
| Time per answer, one at a time | 4.6 s median (1.9-12.8) | section context with the images in place, 10 questions |
| Time per step | query embedding 46 ms, search about 1.6 ms, reranker 129 ms | reranker in batches of 32 questions; the search through the index alone |
| VRAM | 14.5 of 16.4 GB | answer model, query embedding and reranker loaded together |
<!-- /rag-table -->

Against the reference of 2026-10-16, on the same questions of the sample:

<!-- rag-table src="rag-2026-11-20-reference-a" rows="against_before" cols="questions=Questions;count:int=How many;score_before:.2f=Score, 2026-10-16;score_now:.2f=Score, 2026-11-20;good_before:%=Good before;good_now:%=Good now;wrong_before:%=Wrong before;wrong_now:%=Wrong now" -->
| Questions | How many | Score, 2026-10-16 | Score, 2026-11-20 | Good before | Good now | Wrong before | Wrong now |
|---|---|---|---|---|---|---|---|
| the same questions | 89 | 8.43 | 8.36 | 85% | 83% | 1% | 3% |
| the questions revised | 10 | 2.95 | 5.55 | 40% | 60% | 30% | 0% |
| out of scope | 20 | 10.00 | 10.00 | 100% | 100% | 0% | 0% |
| all | 119 | 8.23 | 8.40 | 84% | 84% | 3% | 3% |
<!-- /rag-table -->

- **The configuration holds**: on the 89 questions that stayed the same,
  8.36 against 8.43, and over 2 points apart 2 answers worse, none better,
  87 the same.
- **The bench was the weak part.** The search of the precise questions
  goes from 0.742 to 0.804 doc@1 with the questions revised, and the 10
  of them in the sample from 2.95 to 5.55, with no wrong answer left. The
  one that gets worse asks for a value that only an example in a
  screenshot shows: the bot now finds the right section and says it does
  not know.
- With the images in place an answer takes 4.6 s in the median, one at a
  time; the three models of an answer stay loaded together.

### Scope B (2026-10-18)

The configuration of scope A, unchanged, on a corpus of another kind:
PDFs, scans and Office files instead of a wiki. Since 2026-10-18 the scans
and the PDF of tables and charts are converted by the OCR model.

<!-- rag-table src="rag-2026-10-17-reference-b" rows="config" cols="setting=Setting;value=Value" -->
| Setting | Value |
|---|---|
| Documents | the docling plugin; the scanned PDFs and the PDF of tables and charts through the ocr plugin (MinerU2.5); slide decks one section per slide with the speaker notes |
| Image descriptions | Qwen3-VL (7 images) |
| Cut, embedding, store, reranker, context, answer model | as scope A |
| Judges | gemma4:12b and qwen3:14b (Claude Opus judged the documents as docling converted them: 8.06) |
| Versions | gosidian v2.96.0, database plugin 0.5.0, docling 0.5.3, ocr 0.1.0; Ollama 0.40.3, llama.cpp b11540 |
| Hardware | as scope A |
<!-- /rag-table -->

<!-- rag-table src="rag-2026-10-17-reference-b" rows="results" cols="measure=Measure;value=Value;note=Note" -->
| Measure | Value | Note |
|---|---|---|
| Answers: score (2 local judges) | 8.89 | gemma4 8.69, qwen3 9.08; 119 questions |
| Answers: good / wrong / invented | 92% / 3% / 0% | — |
| Answers: precise / broad / no answer | 8.97 / 7.65 / 10 | "I don't know" on all 20 without an answer |
| Search recall | not measured | the questions are not anchored to a section |
| Time per answer | not measured | same models and card as scope A |
<!-- /rag-table -->

- The pipeline built on the wiki carries over: 92% good answers, no
  invented one, "I don't know" on every question without an answer.
- The slide decks of the training courses matter: without them the score
  drops from 8.83 to 7.98, and the questions taken from their quizzes
  from 8.84 to 6.71, on the documents as docling converted them
  ([details](#a-second-corpus-and-a-third-judge-2026-10-17)).
- The weakest topic, risk assessment, depends on figures that sit in the
  tables and charts of one PDF. With that PDF converted by docling it
  scored 4.9 on 8 questions; through the OCR model, 7.1
  ([details](#the-ocr-plugin-2026-10-18)). Its one question still wrong
  is a miss of the search, not of the conversion.

### Scope C (2026-10-19)

The configuration of scope A with what a corpus of manuals in many
languages adds: the bot reads the language and the revision a question
asks for and searches the manuals of that language, the reranker reads
40 candidates, and the descriptions of the images are in the text they
illustrate. One family of machines: 29 documents (7 models, 8
languages), each with up to four revisions.

<!-- rag-table src="rag-2026-10-19-reference-c" rows="config" cols="setting=Setting;value=Value" -->
| Setting | Value |
|---|---|
| Documents | the docling plugin 0.5.0; each manual a document per model and language, its revisions kept as the git history of the note |
| Image descriptions | figures: Qwen3-VL-8B-Instruct FP8 on vLLM, at least 1 MP; icons: Gemma 4 12B QAT w4a16; in the language of the manual. A figure's description in the paragraph of its text (media_paragraphs: join); an icon's label followed by the first sentence of its description, the first time (icon_descriptions: first) |
| Language and revision | gemma4:12b reads them from the question; the search keeps the paragraphs of that language and of the bot's scopes (a model or the family), of the revision asked for; Italian and English when the language has no manual |
| Cut, embedding, store | as scope A |
| Reranker | bge-reranker-v2-m3 on 40 candidates |
| Context and answer | as scope A: k 5, the section of each paragraph, images in place, gemma4:12b with 12,288 tokens; the same text in several manuals given once; the answer in the language of the question |
| Judges | gemma4:12b and qwen3:14b |
| Versions | gosidian development build released as v2.99.0 (the cut rules media_paragraphs and icon_descriptions), database plugin 0.5.0, docling 0.5.0; Ollama 0.40.3, llama.cpp b11540, vLLM 0.31.0 |
| Hardware | as scope A |
<!-- /rag-table -->

<!-- rag-table src="rag-2026-10-19-reference-c" rows="results" cols="measure=Measure;value=Value;note=Note" -->
| Measure | Value | Note |
|---|---|---|
| Answers: score (2 local judges) | 7.86 | gemma4 8.06, qwen3 7.66; 277 questions |
| Answers: good / wrong / not found | 80% / 5% / 5% | — |
| Answers: precise / broad / no answer | 8.47 / 6.56 / 2.50 | no answer: 4 questions, whose manual does not hold the answer |
| By language (30 questions each, 29 in Croatian) | 7.10 to 8.58 | HR lowest, FR highest |
| Revisions: the first / the latest | 6.88 / 8.92 | 12 questions each, asked for the first revision and without one |
| Models / no manual / family | 8.56 / 7.00 / 8.30 | 24 questions on data that differ between models; 10 in German, from the Italian and English manuals; 10 without a model |
| Figures (20 questions) | 8.12 | details the text leaves to the drawing 5.38, pictograms 9.96 |
| Understood: language / revision | 97% / 100% | German falls back to the Italian and English manuals in 90% of its questions |
| Sources: expected document given / section cited | 93% / 81% | — |
| Time | about 4-5 s per answer | 277 answers in 20-23 minutes with the queue full; one at a time not measured |
<!-- /rag-table -->

- **Language and revision**: the bot reads the language of 97% of the
  questions and the revision asked for in all of them. In German, which
  has no manual, it searches the Italian and English ones: 9 answers of
  10 come from them; for the tenth the search brought a neighbouring
  procedure instead of the one asked, and the model said it did not find
  it.
- **By language** the score goes from 7.10 (Croatian) to 8.58 (French).
  Croatian is also where the two judges are farthest apart (3.2 points
  on average, 0.8-1.7 in the other languages).
- **The first revision is the weak case** (6.88 against 8.92 for the
  latest): its passages are the paragraphs the latest revision changed,
  kept with their dates, and its 12 questions move the most from one run
  to the next (5.71 to 6.88 over the five runs).
- **Broad questions** score below precise ones, as in the other scopes,
  more here: a broad answer puts together several sections of a manual,
  and the judges agree less on it (2.6 points apart on average, 1.0 on
  precise questions).
- **The images** count once described into their text: described as
  paragraphs of their own, with 20 candidates, they cost half a point
  overall and 3.2 on the questions on models; joined, and with the
  icons described, they cost nothing (7.86 against 7.80 without
  descriptions) and answer the questions on the figures (8.12 against
  3.75; [details](#images-in-the-chunks-of-a-manual-2026-10-19)).

## Part 2 — The benchmarks behind the choices

### Embedding model (2026-10-12)

**Choice: Qwen3-Embedding-8B on Ollama (Q4_K_M), chosen 2026-10-14.** The
best local model, level with the best one behind an API. It is about eight
times slower than EmbeddingGemma (an article of 256 chunks: about 28 s
against 5 s), a cost paid once, when documents are loaded: the 74,367
chunks of scope A took 1 h 40 min.

MRR of the right chunk; seconds for the 488 Belebele passages in batches
of 32. Local models:

<!-- rag-table src="rag-2026-10-12-embedding-models" rows="results" where="local=True" cols="model=Model;where=Where, size;dims=Dimensions;mrr_d:.3f=Scope D;mrr_belebele:.3f=Belebele;seconds_488:.1f=Seconds" -->
| Model | Where, size | Dimensions | Scope D | Belebele | Seconds |
|---|---|---|---|---|---|
| **Qwen3-Embedding-8B** | Ollama, Q4_K_M, 4.7 GB | 4096 | 0.903 | 0.983 | 40.6 |
| Nemotron-3-Embed-1B | llama.cpp, Q4_K_M, 749 MB | 2048 | 0.874 | 0.968 | 11.9 |
| Harrier-OSS-v1 0.6B | llama.cpp, Q8_0, 639 MB | 1024 | 0.866 | 0.931 | 13.0 |
| Qwen3-Embedding-4B | Ollama, Q4_K_M, 2.5 GB | 2560 | 0.861 | 0.949 | 27.6 |
| EmbeddingGemma 2 | llama.cpp, Q8_0, 309 MB | 768 | 0.858 | 0.932 | 3.6 |
| EmbeddingGemma 300M | Ollama, 622 MB | 768 | 0.856 | 0.937 | 4.9 |
| snowflake-arctic-embed2 | Ollama, 1.2 GB | 1024 | 0.849 | 0.925 | 5.7 |
| bge-m3 | Ollama, 1.2 GB | 1024 | 0.841 | 0.923 | 4.2 |
| Qwen3-Embedding-0.6B | Ollama, 639 MB | 1024 | 0.833 | 0.920 | 14.3 |
| Granite Embedding R2 311M | llama.cpp, Q8_0, 347 MB | 768 | 0.816 | 0.911 | 2.4 |
| BM25, no vectors | — | — | 0.792 | 0.854 | — |
| granite-embedding 278M | Ollama, 563 MB | 768 | 0.783 | 0.849 | 3.2 |
| nomic-embed-text v1.5 | Ollama, 274 MB | 768 | 0.739 | 0.721 | 2.7 |
| all-minilm 33M | Ollama, 67 MB | 384 | 0.467 | 0.577 | 1.9 |
<!-- /rag-table -->

Behind an API, for comparison:

<!-- rag-table src="rag-2026-10-12-embedding-models" rows="results" where="local=False" cols="model=Model;where=Where;dims=Dimensions;mrr_d:.3f=Scope D;mrr_belebele:.3f=Belebele" -->
| Model | Where | Dimensions | Scope D | Belebele |
|---|---|---|---|---|
| gemini-embedding-2 | API | 3072 | 0.907 | 0.961 |
| Qwen3-Embedding-8B | API, FP8 | 4096 | 0.891 | 0.986 |
| voyage-4-large | API | 1024 | 0.888 | 0.965 |
| text-embedding-3-large | API | 3072 | 0.871 | 0.934 |
| text-embedding-3-small | API | 1536 | 0.839 | 0.914 |
| mistral-embed-2312 | API | 1024 | 0.782 | 0.916 |
<!-- /rag-table -->

- **The prefix matters, model by model.** Qwen3-Embedding-8B scores 0.903
  on scope D with its official instruction, 0.883 without one, 0.823 with
  one of ours; EmbeddingGemma drops from 0.856 to 0.809 without its
  prefix. Prefixes belong in the database plugin's preset, per model and
  separately for queries and documents.
- **Cutting the vector costs little** (Matryoshka): Qwen3-Embedding-8B
  from 4096 to 1024 numbers goes from 0.903 to 0.894 on scope D and from
  0.983 to 0.985 on Belebele.
- **A plain hybrid does not help strong models**: BM25 and vectors fused
  with RRF (k = 60) take Qwen3-Embedding-8B from 0.983 to 0.932 on
  Belebele, and lift only the weak models.

### Chunk level, vector size and index (2026-10-15)

**Choice: paragraphs only in the store, Qwen3-Embedding-8B cut to 2048
numbers, Qdrant with `ef` 128.** Scope A, 388 precise and 229 broad
questions, k = 10. gosidian development build released as v2.89.0.

**Vector size and index** — precise questions, all levels in one
collection (74,367 chunks), exact search and HNSW:

<!-- rag-table src="rag-2026-10-15-search-a" rows="results.dims" cols="collection=Collection;doc1:.3f=doc@1;doc10:.3f=doc@10;sec1:.3f=sec@1;sec10:.3f=sec@10;mrr_doc:.3f=MRR doc;mrr_sec:.3f=MRR sec;recall:.3f=Recall;ms=ms" -->
| Collection | doc@1 | doc@10 | sec@1 | sec@10 | MRR doc | MRR sec | Recall | ms |
|---|---|---|---|---|---|---|---|---|
| exact, 1024 | 0.688 | 0.892 | 0.564 | 0.835 | 0.762 | 0.655 | — | — |
| exact, 2048 | 0.693 | 0.892 | 0.584 | 0.841 | 0.765 | 0.668 | — | — |
| exact, 4096 | 0.688 | 0.894 | 0.575 | 0.838 | 0.761 | 0.659 | — | — |
| pgvector HNSW, 1024 | 0.660 | 0.863 | 0.536 | 0.804 | 0.735 | 0.628 | 0.965 | 15.6 |
| pgvector HNSW, 2048 (halfvec) | 0.665 | 0.858 | 0.559 | 0.813 | 0.735 | 0.642 | 0.960 | 24.2 |
| pgvector, 4096 (binary quantization + exact re-ranking) | 0.680 | 0.879 | 0.567 | 0.821 | 0.752 | 0.649 | 0.987 | 8.1 |
| Qdrant HNSW, 1024 | 0.673 | 0.879 | 0.550 | 0.818 | 0.749 | 0.641 | 0.977 | 0.7 |
| Qdrant HNSW, 2048 | 0.683 | 0.887 | 0.573 | 0.832 | 0.757 | 0.658 | 0.983 | 1.3 |
| Qdrant HNSW, 4096 | 0.686 | 0.892 | 0.573 | 0.835 | 0.759 | 0.656 | 0.991 | 2.4 |
<!-- /rag-table -->

- The size counts little: with the exact search 2048 numbers add two
  points of sec@1 over 1024 (7 questions of 358), 4096 sits in between.
- The index counts more: pgvector's HNSW with its default `ef_search` (40)
  loses about three points of doc@10, Qdrant about one.

**Level** — exact search, 2048 numbers; "all" is sections and paragraphs
in one collection:

<!-- rag-table src="rag-2026-10-15-search-a" rows="results.levels" bold="level" cols="set=Questions;level=Level;doc1:.3f=doc@1;doc10:.3f=doc@10;sec1:.3f=sec@1;sec10:.3f=sec@10;mrr_doc:.3f=MRR doc;mrr_sec:.3f=MRR sec" -->
| Questions | Level | doc@1 | doc@10 | sec@1 | sec@10 | MRR doc | MRR sec |
|---|---|---|---|---|---|---|---|
| precise | all | 0.693 | 0.892 | 0.584 | 0.841 | 0.765 | 0.668 |
| precise | sections only | 0.601 | 0.856 | 0.464 | 0.791 | 0.687 | 0.575 |
| precise | **paragraphs only** | 0.686 | 0.894 | 0.584 | 0.855 | 0.763 | 0.675 |
| broad | all | 0.769 | 0.991 | 0.588 | 0.920 | 0.849 | 0.700 |
| broad | sections only | 0.777 | 0.987 | 0.558 | 0.965 | 0.860 | 0.697 |
| broad | **paragraphs only** | 0.751 | 0.987 | 0.588 | 0.925 | 0.843 | 0.707 |
<!-- /rag-table -->

- **No level wins everywhere.** Sections alone lose 9-12 points of doc@1
  and sec@1 on precise questions and gain 1-3 points on broad ones.
  Paragraphs alone are worth all levels together, with 62,357 chunks
  instead of 74,367.
- 30% of the sections are a single paragraph with the same text: in a
  mixed collection they take two of the first *k* places. Leaving them out
  changes the results by a few tenths of a point.
- Searching and answering are two jobs: a short chunk is found better but
  often does not answer on its own. Sections come back as the context of
  the answer (see below), not as what is searched.

**Index width** — collections of paragraphs only, no filter: recall@10 of
the index against the exact search, and ms per question (Qdrant in
batches, pgvector one question at a time):

<!-- rag-table src="rag-2026-10-15-search-a" rows="results.ef" bold="ef" cols="store=Store;dims=Dimensions;ef=ef;recall_precise:.3f=Recall, precise;recall_broad:.3f=Recall, broad;ms=ms" -->
| Store | Dimensions | ef | Recall, precise | Recall, broad | ms |
|---|---|---|---|---|---|
| Qdrant | 1024 | 64 | 0.984 | 0.992 | 0.7 |
| Qdrant | 1024 | 128 | 0.993 | 0.998 | 0.8 |
| Qdrant | 1024 | 256 | 0.996 | 0.998 | 1.1 |
| Qdrant | 2048 | 64 | 0.981 | 0.994 | 1.1 |
| Qdrant | 2048 | **128** | 0.989 | 0.999 | 1.2 |
| Qdrant | 2048 | 256 | 0.994 | 0.999 | 1.6 |
| pgvector | 1024 | 40 | 0.972 | 0.983 | 4.1 |
| pgvector | 1024 | 100 | 0.991 | 0.997 | 6.6 |
| pgvector | 1024 | 200 | 0.995 | 0.997 | 11.8 |
| pgvector | 1024 | 400 | 0.997 | 1.000 | 361 |
| pgvector | 2048 | 40 | 0.960 | 0.982 | 5.8 |
| pgvector | 2048 | 100 | 0.984 | 0.997 | 8.4 |
| pgvector | 2048 | 200 | 0.992 | 0.998 | 12.1 |
| pgvector | 2048 | 400 | 0.996 | 1.000 | 375 |
<!-- /rag-table -->

- `ef` of 100-128 is enough: recall 0.99 or more in both stores, doc@10
  within a point of the exact search, for a millisecond or two.
- pgvector with `ef_search` 400 turns into a sequential scan (361-375 ms):
  the planner prices the index above the table.
- A filter costs the index recall: searching the paragraphs of a mixed
  collection through a filter (84% of the points) gave 0.955-0.965 in
  Qdrant, against 0.98 for a collection of paragraphs only.
- 2048 or 1024: 1-3 points of sec@1 and 1-2 of MRR of the section, almost
  nothing on the document, for twice the space (about 500 MB against 250
  MB for 62,357 paragraphs).

### Reranker (2026-10-15)

**Choice: bge-reranker-v2-m3 (GGUF Q8_0) on `llama-server` next to Ollama,
20 candidates, without the title.** It takes 576 MiB of VRAM, so it stays
loaded with the answer model. Database plugin 0.5.0; the collection
chosen above; questions in batches of 32, ms per question.

<!-- rag-table src="rag-2026-10-15-reranker-a" rows="results" bold="reranker" cols="set=Questions;reranker=Reranker;candidates=Candidates;doc1:.3f=doc@1;doc10:.3f=doc@10;sec1:.3f=sec@1;sec3:.3f=sec@3;sec10:.3f=sec@10;mrr_doc:.3f=MRR doc;ms=ms" -->
| Questions | Reranker | Candidates | doc@1 | doc@10 | sec@1 | sec@3 | sec@10 | MRR doc | ms |
|---|---|---|---|---|---|---|---|---|---|
| precise | none (index only) | — | 0.683 | 0.892 | 0.584 | 0.754 | 0.852 | 0.760 | — |
| precise | **bge-reranker-v2-m3** | 20 | 0.747 | 0.915 | 0.634 | 0.821 | 0.863 | 0.814 | 126 |
| precise | bge-reranker-v2-m3 | 50 | 0.745 | 0.925 | 0.626 | 0.816 | 0.877 | 0.815 | 317 |
| precise | bge-reranker-v2-m3 | 100 | 0.747 | 0.933 | 0.631 | 0.807 | 0.891 | 0.817 | 635 |
| precise | bge-reranker-v2-m3, with the title | 50 | 0.729 | 0.920 | 0.606 | 0.810 | 0.883 | 0.805 | 340 |
| precise | Qwen3-Reranker-0.6B | 20 | 0.711 | 0.918 | 0.603 | 0.807 | 0.866 | 0.791 | 634 |
| broad | none (index only) | — | 0.747 | 0.987 | 0.584 | 0.801 | 0.925 | 0.841 | — |
| broad | **bge-reranker-v2-m3** | 20 | 0.782 | 0.978 | 0.588 | 0.845 | 0.947 | 0.862 | 145 |
| broad | bge-reranker-v2-m3 | 50 | 0.769 | 0.978 | 0.588 | 0.827 | 0.947 | 0.856 | 360 |
| broad | bge-reranker-v2-m3 | 100 | 0.764 | 0.978 | 0.580 | 0.827 | 0.947 | 0.851 | 720 |
| broad | bge-reranker-v2-m3, with the title | 50 | 0.817 | 0.983 | 0.646 | 0.832 | 0.965 | 0.884 | 382 |
| broad | Qwen3-Reranker-0.6B | 20 | 0.742 | 0.983 | 0.580 | 0.792 | 0.951 | 0.842 | 774 |
<!-- /rag-table -->

- **It helps precise questions most**: +6.4 points of doc@1, +5 of sec@1,
  +6.7 of sec@3. On broad questions +3.5 of doc@1.
- **More candidates do not move the first place.** 20, 50 and 100 give
  the same doc@1 and sec@1; more candidates lift only places 5-10, at a
  time that grows with them.
- **The title** (the path "document > section" before the text) helps
  broad questions (+4.8 doc@1) and costs precise ones (−1.6): on the
  answers it made no difference, so it stays off.
- **Qwen3-Reranker-0.6B** is below bge-reranker-v2-m3 everywhere, five
  times slower and 3.6 GB of VRAM against 0.6.
- The reranker's context is 4,096 tokens for the question and the text: a
  paragraph of 8,000 characters (a table) made 4,149 tokens and failed.
  Hence `max_chars` 4000 in the preset.

### A reranker for long pages (2026-11-20)

**Choice: bge-reranker-v2-m3 stays the default. Qwen3-Reranker-4B is the
one to add for an index of whole pages, at ten times the time.** On ViDoRe
V3 bge-reranker-v2-m3 added nothing ([public corpus](#public-corpus-vidore-v3-2026-10-20)),
on scope A it decided the choice above: two rerankers were measured on
both, each on a llama-server of its own (`--reranking`, GGUF Q8_0). On
ViDoRe, the 20 whole pages the cosine search found for each question,
reordered and scored as the reference run; the questions in English and
Italian, drawn at random (seed 200) from all eight corpora:

<!-- rag-table src="rag-2026-11-20-reranker-long-pages" rows="results.vidore" bold="reranker" cols="reranker=Reranker;max_chars:int=Characters per page;ndcg10:.1f=NDCG@10;recall10:.1f=recall@10;mrr10:.1f=MRR@10;ms_median:int=ms, median;ms_p95:int=ms, p95" -->
| Reranker | Characters per page | NDCG@10 | recall@10 | MRR@10 | ms, median | ms, p95 |
|---|---|---|---|---|---|---|
| none (cosine only) | — | 52.8 | 58.3 | 64.1 | — | — |
| **bge-reranker-v2-m3** | 4,000 | 52.6 | 57.6 | 63.0 | — | — |
| bge-reranker-v2-m3 | 12,000 | 53.5 | 58.7 | 64.0 | 1,173 | 3,003 |
| Qwen3-Reranker-4B | 12,000 | 60.1 | 62.8 | 71.1 | 9,354 | 15,893 |
<!-- /rag-table -->

<!-- rag-table src="rag-2026-11-20-reranker-long-pages" rows="results.vidore_by_corpus" cols="group=Corpus;questions:int=Questions;cosine:.1f=Cosine;bge4000:.1f=bge, 4,000;bge12000:.1f=bge, 12,000;qwen3:.1f=Qwen3-4B, 12,000" -->
| Corpus | Questions | Cosine | bge, 4,000 | bge, 12,000 | Qwen3-4B, 12,000 |
|---|---|---|---|---|---|
| computer_science | 215 | 71.0 | 70.0 | 70.3 | 76.0 |
| energy | 254 | 58.4 | 60.3 | 60.6 | 68.6 |
| finance_en | 285 | 53.1 | 52.1 | 56.9 | 62.3 |
| finance_fr | 285 | 38.7 | 36.1 | 37.2 | 45.7 |
| hr | 125 | 56.2 | 54.1 | 54.8 | 65.9 |
| industrial | 255 | 39.0 | 41.0 | 40.9 | 50.4 |
| pharmaceuticals | 333 | 61.2 | 61.6 | 61.6 | 64.9 |
| physics | 257 | 48.9 | 48.1 | 48.1 | 52.4 |
<!-- /rag-table -->

<!-- rag-table src="rag-2026-11-20-reranker-long-pages" rows="results.vidore_by_language" cols="group=Language;questions:int=Questions;cosine:.1f=Cosine;bge4000:.1f=bge, 4,000;bge12000:.1f=bge, 12,000;qwen3:.1f=Qwen3-4B, 12,000" -->
| Language | Questions | Cosine | bge, 4,000 | bge, 12,000 | Qwen3-4B, 12,000 |
|---|---|---|---|---|---|
| English | 980 | 52.6 | 53.8 | 54.6 | 59.9 |
| Italian | 1,029 | 53.1 | 51.3 | 52.5 | 60.3 |
<!-- /rag-table -->

Then on scope A, its paragraphs and the bench of the search above, 20
candidates, 4,000 characters for both:

<!-- rag-table src="rag-2026-11-20-reranker-long-pages" rows="results.scope_a" bold="reranker" cols="set=Questions;reranker=Reranker;doc1:.3f=doc@1;doc10:.3f=doc@10;sec1:.3f=sec@1;sec3:.3f=sec@3;sec10:.3f=sec@10;mrr_doc:.3f=MRR doc;mrr_sec:.3f=MRR sec;ms=ms" -->
| Questions | Reranker | doc@1 | doc@10 | sec@1 | sec@3 | sec@10 | MRR doc | MRR sec | ms |
|---|---|---|---|---|---|---|---|---|---|
| precise | **bge-reranker-v2-m3** | 0.742 | 0.912 | 0.628 | 0.818 | 0.863 | 0.811 | 0.724 | 127 |
| precise | Qwen3-Reranker-4B | 0.755 | 0.912 | 0.648 | 0.807 | 0.872 | 0.816 | 0.734 | 1293 |
| broad | **bge-reranker-v2-m3** | 0.799 | 0.978 | 0.606 | 0.836 | 0.947 | 0.871 | 0.730 | 145 |
| broad | Qwen3-Reranker-4B | 0.817 | 0.987 | 0.597 | 0.845 | 0.960 | 0.887 | 0.733 | 1567 |
<!-- /rag-table -->

Question by question, the questions whose document or section one puts
first and the other does not:

<!-- rag-table src="rag-2026-11-20-reranker-long-pages" rows="results.scope_a_paired" cols="set=Questions;measure=Measure;only_bge:int=Only bge;only_qwen3:int=Only Qwen3-4B" -->
| Questions | Measure | Only bge | Only Qwen3-4B |
|---|---|---|---|
| precise | doc@1 | 19 | 24 |
| precise | sec@1 | 22 | 29 |
| broad | doc@1 | 16 | 20 |
| broad | sec@1 | 27 | 25 |
<!-- /rag-table -->

- **On whole pages Qwen3-Reranker-4B gains 7.5 points** of NDCG@10 over
  the cosine and over bge, in every corpus, from +3.3 (pharmaceuticals)
  to +11.8 (hr), and in Italian as much as in English.
- **A longer text is not what bge lacked.** At 12,000 characters it
  gains a point, on the long pages of the financial statements, and in
  Italian it stays under the cosine.
- **On the paragraphs of scope A the two tie.** Qwen3-4B is a little
  higher on doc@1 and lower on sec@1 of the broad questions, but question
  by question each finds first what the other misses about as often:
  within the noise, at ten times the time (1.3 s a question against
  0.13). The paragraphs are short (150 to 360 tokens) and nothing was cut.
- **Its cost**: 4.3 GB of weights; with 8,192 tokens of context and its
  batch as large, 10.6 GB of VRAM, so not beside the answer model on a
  16 GB card; with 4,096, about 3 GB beside the embedding model.
- In October Qwen3-Reranker-0.6B lost to bge on scope A; the 4B is the
  first reranker found here that helps on long pages.

### Image descriptions (2026-10-14)

**Choice: two passes on vLLM — screenshots with Qwen3-VL-8B-Instruct FP8 at
a minimum of 1 MP, icons with Gemma 4 12B (QAT w4a16) and a prompt that
describes the shape.** The description of each image goes into the text of
the chunk, where the image sits. Scope A: a sample of 31 images from 4
articles (4 icons, 27 screenshots), then 29 different icons from 8
articles, each with the sentence around it. Judge: Claude Opus 5.5, three
blind sessions; best description of each image, descriptions with errors,
a score from 1 to 5.

<!-- rag-table src="rag-2026-10-14-image-descriptions-a" rows="results.models" cols="config=Configuration;quant=Weights;resolution=Resolution;s_per_image:.2f=s per image;tokens:int=Tokens, 31 images;vram_gb:.1f=VRAM GB;best=Best;errors=With errors;score:.2f=Score;score_icons:.2f=Icons;score_screens:.2f=Screenshots" -->
| Configuration | Weights | Resolution | s per image | Tokens, 31 images | VRAM GB | Best | With errors | Score | Icons | Screenshots |
|---|---|---|---|---|---|---|---|---|---|---|
| Ollama, Qwen3-VL-8B-Instruct | Q4_K_M | scaled to about 1 MP or more (Ollama's default) | 3.84 | 49,864 | — | 6 | 9 | 3.10 | 2.50 | 3.19 |
| vLLM, Qwen3-VL-8B-Instruct | FP8 | original resolution | 1.03 | 29,282 | 12.9 | — | — | — | — | — |
| **vLLM, Qwen3-VL-8B-Instruct** | FP8 | at least 1 MP | 1.52 | 49,891 | 12.9 | 6 | 11 | 3.16 | 2.75 | 3.22 |
| vLLM, Qwen3.5-9B | AWQ | original resolution | 1.13 | 27,963 | 13.4 | — | — | — | — | — |
| vLLM, Qwen3.5-9B | AWQ | at least 1 MP | 1.42 | 48,583 | 13.4 | 7 | 18 | 3.03 | 1.75 | 3.22 |
| vLLM, Gemma 4 12B | QAT w4a16 | original resolution | 1.32 | 22,922 | 15.0 | 12 | 17 | 3.19 | 4.75 | 2.96 |
<!-- /rag-table -->

Icons, 29:

<!-- rag-table src="rag-2026-10-14-image-descriptions-a" rows="results.icons" cols="config=Configuration;best=Best;errors=With errors;score:.2f=Score;s_per_icon:.2f=s per icon" -->
| Configuration | Best | With errors | Score | s per icon |
|---|---|---|---|---|
| **vLLM, Gemma 4 12B** | 19 | 1 | 3.90 | 0.69 |
| vLLM, Qwen3-VL-8B, default minimum resolution | 6 | 3 | 3.48 | 0.38 |
| vLLM, Qwen3-VL-8B, at least 1 MP | 4 | 4 | 3.41 | 0.90 |
<!-- /rag-table -->

<!-- rag-table src="rag-2026-10-14-image-descriptions-a" rows="results.prompts" cols="prompt=Icon prompt, on Gemma 4;best=Preferred;errors=With errors;score:.2f=Score" -->
| Icon prompt, on Gemma 4 | Preferred | With errors | Score |
|---|---|---|---|
| v2: what the icon does in the sentence | — | 2 | 3.34 |
| **v3: what it shows (shapes, symbols, colours), the text on the button, what it does** | 23 | 9 | 3.90 |
<!-- /rag-table -->

- **Resolution decides, not the engine.** Ollama scales every image to
  about 1 MP or more (a 16×16 icon costs 1,031 tokens). vLLM at the
  original resolution spends a third of the tokens and its descriptions
  leave out values Ollama reads: names, ports, dates, codes. At the same
  resolution vLLM gives Ollama's result 2.5 times faster.
- **No model is clearly best on screenshots.** Gemma 4 wins on icons and
  makes more errors on screenshots, hence two passes.
- The icon prompt v3 (shapes and colours, then the text on the button,
  then what it does) is preferred in 23 icons of 29, with more errors in
  naming the shape; a more cautious variant removed some errors and made
  the descriptions vague.
- The judges were strict (typos in labels, O for 0 in codes) and flagged
  nine of their own verdicts as debatable.

The full run on scope A:

<!-- rag-table src="rag-2026-10-14-image-descriptions-a" rows="results.full_run" cols="pass=Pass;model=Model;described:int=Described;failed=Failed;time=Time;rate=Rate;vram_gb:.1f=VRAM GB" -->
| Pass | Model | Described | Failed | Time | Rate | VRAM GB |
|---|---|---|---|---|---|---|
| screenshots | Qwen3-VL-8B-Instruct FP8, at least 1 MP | 14,903 | 0 | 6 h 01 min | 0.69 a second | 12.9 |
| icons | Gemma 4 12B QAT w4a16, prompt v3 | 1,808 | 0 | 20 min | 1.6 a second | 15.0 |
<!-- /rag-table -->

### The answer: context, k and model (2026-10-16)

**Choice: the section of each paragraph found as context, k = 5, 20
candidates without the title, no reranker threshold, `gemma4:12b` with
12,288 tokens of context and `max_tokens` 1000, images of the sources
placed in the answer.** Scope A, 120 questions: 60 precise, 40 broad, 20
without an answer in the documents (10 plausible for that software but not
covered, 10 off-topic). Each variant changes one thing from the base
(reranker on 20 candidates, 5 paragraphs, `gemma4:12b`); two judges on
every answer.

<!-- rag-table src="rag-2026-10-16-answers-a" rows="results.variants" cols="label=Variant;change=What changes;score:.2f=Score;score_gemma:.2f=gemma4;score_qwen:.2f=qwen3;good:%=Good;wrong:%=Wrong;precise:.2f=Precise;broad:.2f=Broad;out_of_scope:.1f=No answer;gosidian=gosidian" -->
| Variant | What changes | Score | gemma4 | qwen3 | Good | Wrong | Precise | Broad | No answer | gosidian |
|---|---|---|---|---|---|---|---|---|---|---|
| base | reranker on 20 candidates, 5 paragraphs, gemma4 12B | 7.05 | 7.01 | 7.08 | 67% | 8% | 7.47 | 4.94 | 10.0 | v2.91.1 |
| no reranker | the first 5 paragraphs of the index | 6.34 | 6.44 | 6.23 | 60% | 13% | 7.03 | 3.48 | 10.0 | v2.91.1 |
| 50 candidates | the reranker reads 50 | 6.75 | 6.76 | 6.75 | 65% | 9% | 6.67 | 5.26 | 10.0 | v2.91.1 |
| title | the reranker reads the path of headings too | 7.16 | 7.08 | 7.24 | 69% | 8% | 7.58 | 5.13 | 10.0 | v2.91.1 |
| k 3 | 3 paragraphs | 6.12 | 6.35 | 5.89 | 58% | 13% | 7.15 | 2.64 | 10.0 | v2.91.1 |
| k 8 | 8 paragraphs | 7.54 | 7.49 | 7.59 | 73% | 4% | 7.65 | 6.15 | 10.0 | v2.91.1 |
| qwen3 14B | answer model qwen3:14b instead of gemma4:12b | 6.21 | 5.85 | 6.57 | 57% | 13% | 6.88 | 4.05 | 8.5 | v2.91.1 |
| section | each paragraph found brings its whole section | 7.98 | 8.03 | 7.92 | 83% | 8% | 7.67 | 7.43 | 10.0 | v2.91.1 |
| section, k 8 | section, with 8 paragraphs found | 7.47 | 7.49 | 7.45 | 77% | 8% | 6.60 | 7.51 | 10.0 | v2.91.1 |
| section, v5 | section; the question rewritten with the history; a fixed "I don't know" | 8.19 | 8.15 | 8.23 | 83% | 4% | 7.61 | 8.16 | 10.0 | v2.93.0 |
| **section + images** | section; the images of the sources placed in the answer | 8.17 | 8.21 | 8.13 | 83% | 3% | 7.72 | 7.93 | 10.0 | v2.94.0 |
| section + images, v2 | the same, with the prompt that puts each image under its step | 8.08 | 8.13 | 8.03 | 83% | 5% | 7.55 | 7.93 | 10.0 | v2.94.0 |
| neighbours + images | the paragraph with its neighbours instead of the section | 7.60 | 7.50 | 7.69 | 74% | 4% | 6.83 | 7.55 | 10.0 | v2.94.0 |
| document + images | the whole document of each paragraph found | 7.99 | 8.07 | 7.91 | 80% | 3% | 7.35 | 7.95 | 10.0 | v2.94.0 |
<!-- /rag-table -->

Time per answer, one question at a time (10 questions):

<!-- rag-table src="rag-2026-10-16-answers-a" rows="results.latency" cols="label=Variant;median_s:.1f=Median s;range_s=Range s;prompt_tokens_median:int=Prompt tokens" -->
| Variant | Median s | Range s | Prompt tokens |
|---|---|---|---|
| base | 3.8 | 1.9-7.1 | — |
| k 8 | 4.3 | — | — |
| section | 5.8 | 3.4-13.1 | 2,066 |
| section, k 8 | 6.6 | — | — |
<!-- /rag-table -->

- **The whole section is the largest gain**: broad questions go from 4.94
  to 7.43. With 8 paragraphs the sections water down the precise answers
  (6.60). The paragraph with its neighbours scores lower (7.60), the whole
  document a little lower (7.99).
- **The reranker is worth +0.7**; 50 candidates and the title bring
  nothing on the answers.
- **`qwen3:14b` answers worse** (6.21) and, at 10.8 GB, does not fit next
  to the question embedding model: Ollama swaps them and each answer takes
  about three times as long. On a larger card it would deserve another
  try.
- **"I don't know"**: `gemma4:12b` says by itself that the documentation
  does not cover it on all 20 questions without an answer; `qwen3:14b`
  sometimes invents. A reranker threshold never raises the score: a cut
  below 0.5 removes only good answers.
- **The judges agree**: per variant they are 0.05-0.7 points apart, nearly
  always less than 0.3. The `qwen3` judge too scores the answers of
  `qwen3:14b` below those of `gemma4:12b`, so the choice does not come
  from a judge that prefers its own family.
- **Context size**: Ollama's OpenAI-compatible API gives `gemma4:12b`
  4,096 tokens of context and cuts a longer prompt without a word. Answer
  and judge models run as copies with `num_ctx` 12,288; the three models
  of a message then take 14.8 GB.
- `max_tokens` 700 cut 2 answers of 120, hence 1000.
- **Images in place**: 84% of the answers carry images (208 in all), and
  the paragraph above an image cites that image's source in 89% of cases.

### A second corpus and a third judge (2026-10-17)

Scope B, 119 questions, the reference configuration; with and without the
five slide decks of the training courses. Claude Opus (through the claude
plugin) judged the reference variant as a third judge; the score is the
mean of the two local judges (with Claude too, 8.57).

<!-- rag-table src="rag-2026-10-17-answers-b" rows="results.variants" cols="label=Variant;score:.2f=Score;score_gemma:.2f=gemma4;score_qwen:.2f=qwen3;score_claude:.2f=Claude;good:%=Good;wrong:%=Wrong;invented:%=Invented;precise:.2f=Precise;broad:.2f=Broad;out_of_scope:.1f=No answer" -->
| Variant | Score | gemma4 | qwen3 | Claude | Good | Wrong | Invented | Precise | Broad | No answer |
|---|---|---|---|---|---|---|---|---|---|---|
| **with the courses** | 8.83 | 8.68 | 8.98 | 8.06 | 92% | 3% | 0% | 8.86 | 7.72 | 10.0 |
| without the courses | 7.98 | 7.81 | 8.16 | — | 83% | 6% | 0% | 7.64 | 7.37 | 10.0 |
<!-- /rag-table -->

<!-- rag-table src="rag-2026-10-17-answers-b" rows="results.by_origin" cols="origin=Questions;questions=n;with_courses:.2f=With the courses;without_courses:.2f=Without" -->
| Questions | n | With the courses | Without |
|---|---|---|---|
| quizzes of the training courses | 40 | 8.84 | 6.71 |
| written by Claude Sonnet | 59 | 8.43 | 8.16 |
<!-- /rag-table -->

Correlation of the scores between judges, per answer:

<!-- rag-table src="rag-2026-10-17-answers-b" rows="results.judges" cols="pair=Judges;correlation:.2f=Correlation" -->
| Judges | Correlation |
|---|---|
| Claude and gemma4 | 0.83 |
| Claude and qwen3 | 0.63 |
| gemma4 and qwen3 | 0.82 |
<!-- /rag-table -->

- The speaker notes of the courses often say more than the slides: a
  converter that loses them loses those answers.
- Claude is the strictest judge on broad answers (6.09 against 7.72 of
  the local judges). Its 119 scores took 10 minutes and about 28% of a
  five-hour usage window of a Claude subscription: a check, not a routine.

### Document converter (2026-10-17)

**Choice: docling 0.5.0 stays the default converter, now with `office:
auto` and `picture_text`; for scans and hard PDFs a small OCR vision model
is the candidate for a second converter plugin**: picked on 2026-10-18,
[the OCR plugin](#the-ocr-plugin-2026-10-18). Scopes B and C: 30 single
pages with codes (B-01…B-18, C-01…C-12) plus whole documents for the
timings and the Word files. The reference of each page is a transcription
by Claude Opus from the page image, under fixed rules: headings at their
levels, tables in markdown (HTML when cells are merged), a placeholder
where each image sits, page headers and footers left out. Five of them are
being checked by hand; until then the reference is a model's reading. The
image descriptions are not part of this benchmark: they are a later step
of the pipeline, the same for every converter.

Values from 0 to 1, 1 meaning as the reference; there is no overall score,
the winner is picked format by format, as a pipeline can. *text*: 1 −
normalized character edit distance; *words*: F1 on the words; *headings*:
F1 of the headings; *levels*: matched headings at the right level;
*order*: blocks in the reference's order; *tables*: F1 on the cells;
*structure*: tables with the right rows and columns; *images*: their
number, and their position after the right block; *clean*: page headers
and footers removed. "(original file)": the tool read the Word, PowerPoint
or Excel file instead of the PDF, measured on the stretch of the document
that matches the page; Claude converted the whole manuals page by page.

The tools:

<!-- rag-table src="rag-2026-10-17-conversion-bc" rows="tools" cols="label=Tool;where=Where;what=What;license=License" -->
| Tool | Where | What | License |
|---|---|---|---|
| docling 0.4.0 | CPU | docling plugin 0.4.0 (docling 2.132.0): PDF through pypdfium2, Office files through LibreOffice to PDF, no OCR | MIT; models CDLA-Permissive-2.0, Apache-2.0, MIT |
| docling 0.4.0 + OCR | CPU | as docling 0.4.0 with OCR (RapidOCR, PP-OCR models) | as docling |
| docling 0.4.0, docling-parse | CPU | as docling 0.4.0 with the docling-parse PDF backend | as docling |
| docling 0.4.0, office: native | CPU | Word read by docling's own reader instead of through PDF | as docling |
| docling 0.5.0 | CPU | office: auto (Word read natively unless a third of its figures have drawings on top) and picture_text (the text inside a figure written under it) | as docling |
| MarkItDown 0.1.8 | CPU | — | MIT |
| Kreuzberg 4.10.4 | CPU | with Tesseract OCR | MIT |
| Kreuzberg 4.10.4, .doc read directly | CPU | the old .doc read without LibreOffice | MIT |
| pandoc 3.11 | CPU | native Office files only | GPL-2.0-or-later (an external program) |
| MinerU 3.4.5 | CPU | pipeline backend | Apache-2.0 with conditions; its CPU models (PDF-Extract-Kit) AGPL-3.0 |
| MinerU 3.4.5 VLM | GPU | MinerU2.5-Pro-2605, 1.2B, on vLLM | weights Apache-2.0; client as MinerU |
| PaddleOCR-VL-1.6 | GPU | 0.9B on vLLM, layout model PP-DocLayoutV3 on the CPU | Apache-2.0 |
| dots.ocr | GPU | 1.7B language model and 1.2B vision encoder, on vLLM | MIT plus a licence agreement with use restrictions |
| GLM-OCR | GPU | 0.9B on vLLM, layout model PP-DocLayoutV3 | MIT; its SDK depends on PyMuPDF (AGPL-3.0) |
| OvisOCR2 | GPU | 0.8B on vLLM | Apache-2.0 |
| olmOCR-2 | GPU | 7B, FP8, on vLLM; plain text, no headings or figures | Apache-2.0 |
| granite-docling | GPU | 258M in docling's VLM pipeline, on vLLM | Apache-2.0 |
| Marker 2.0.0 | GPU | surya-ocr-2 on vLLM | code Apache-2.0, weights a modified OpenRAIL-M: a yardstick only, never a plugin |
| Claude Sonnet 5.5 | API | from the one-page PDF, a converter's prompt; scope C only, whose content is public | a hosted model |
| DeepSeek-OCR | GPU | did not start: the Triton kernel of its vision encoder does not compile in vLLM 0.31.0 | MIT |
<!-- /rag-table -->

**Scanned pages** (scope B, 5 pages):

<!-- rag-table src="rag-2026-10-17-conversion-bc" rows="scores" where="group=scan" cols="label=Tool;text:.2f=Text;words:.2f=Words;headings:.2f=Headings;levels:.2f=Levels;order:.2f=Order;clean:.2f=Clean" -->
| Tool | Text | Words | Headings | Levels | Order | Clean |
|---|---|---|---|---|---|---|
| docling 0.4.0 | 0.00 | 0.00 | 0.00 | — | — | 1.00 |
| docling 0.5.0 | 0.00 | 0.00 | 0.00 | — | — | 1.00 |
| docling 0.4.0 + OCR | 0.89 | 0.91 | 1.00 | 0.50 | 0.97 | 0.46 |
| docling 0.4.0, docling-parse | 0.00 | 0.00 | 0.00 | — | — | 1.00 |
| dots.ocr | 0.99 | 0.99 | 1.00 | 1.00 | 1.00 | 1.00 |
| GLM-OCR | 0.98 | 0.97 | 1.00 | 1.00 | 1.00 | 0.85 |
| granite-docling | 0.68 | 0.70 | 1.00 | 0.50 | 1.00 | 0.62 |
| Kreuzberg 4.10.4 | 0.90 | 0.92 | 0.00 | — | 1.00 | 0.00 |
| Marker 2.0.0 | 0.93 | 0.97 | 1.00 | 1.00 | 1.00 | 0.50 |
| MarkItDown 0.1.8 | 0.00 | 0.00 | 0.00 | — | — | 1.00 |
| MinerU 3.4.5 | 0.89 | 0.90 | 1.00 | 1.00 | 0.98 | 0.73 |
| MinerU 3.4.5 VLM | 0.92 | 0.96 | 1.00 | 0.50 | 1.00 | 0.54 |
| olmOCR-2 | 1.00 | 0.99 | 0.00 | — | 1.00 | 1.00 |
| OvisOCR2 | 0.91 | 0.93 | 1.00 | 1.00 | 1.00 | 0.00 |
| PaddleOCR-VL-1.6 | 0.98 | 0.97 | 1.00 | 1.00 | 1.00 | 0.77 |
<!-- /rag-table -->

**Text PDFs** (scope B, 9 pages with tables, wide tables, an index):

<!-- rag-table src="rag-2026-10-17-conversion-bc" rows="scores" where="group=text-pdf" cols="label=Tool;text:.2f=Text;headings:.2f=Headings;levels:.2f=Levels;tables:.2f=Tables;structure:.2f=Structure;images_n:.2f=Images;images_pos:.2f=Images in place;clean:.2f=Clean" -->
| Tool | Text | Headings | Levels | Tables | Structure | Images | Images in place | Clean |
|---|---|---|---|---|---|---|---|---|
| docling 0.4.0 | 0.97 | 1.00 | 0.27 | 0.88 | 0.90 | 1.00 | 0.67 | 1.00 |
| docling 0.5.0 | 0.97 | 1.00 | 0.27 | 0.88 | 0.90 | 1.00 | 0.67 | 1.00 |
| docling 0.4.0 + OCR | 0.97 | 1.00 | 0.27 | 0.88 | 0.90 | 1.00 | 0.67 | 1.00 |
| docling 0.4.0, docling-parse | 0.96 | 1.00 | 0.27 | 0.81 | 0.90 | 1.00 | 0.67 | 1.00 |
| dots.ocr | 0.97 | 0.90 | 1.00 | 0.93 | 1.00 | 0.00 | 0.00 | 1.00 |
| GLM-OCR | 0.97 | 0.84 | 0.30 | 1.00 | 1.00 | 0.00 | 0.00 | 1.00 |
| granite-docling | 0.40 | 1.00 | 0.27 | 0.16 | 0.20 | 1.00 | 1.00 | 1.00 |
| Kreuzberg 4.10.4 | 0.88 | 0.21 | 0.50 | 0.00 | 0.00 | 0.78 | 0.00 | 0.29 |
| Marker 2.0.0 | 0.88 | 1.00 | 0.27 | 0.81 | 0.60 | 0.00 | 0.00 | 1.00 |
| MarkItDown 0.1.8 | 0.82 | 0.00 | — | 0.02 | 0.00 | 0.00 | 0.00 | 0.24 |
| MinerU 3.4.5 | 0.96 | 0.90 | 0.80 | 0.99 | 1.00 | 0.00 | 0.00 | 1.00 |
| MinerU 3.4.5 VLM | 0.98 | 0.67 | 0.33 | 1.00 | 1.00 | 0.00 | 0.00 | 1.00 |
| olmOCR-2 | 0.99 | 0.00 | — | 0.98 | 0.90 | 0.00 | 0.00 | 1.00 |
| OvisOCR2 | 0.92 | 0.81 | 0.50 | 1.00 | 1.00 | 0.00 | 0.00 | 0.15 |
| PaddleOCR-VL-1.6 | 0.98 | 0.84 | 0.50 | 1.00 | 1.00 | 0.00 | 0.00 | 1.00 |
<!-- /rag-table -->

**Word, whole documents** (3 .docx manuals of scope C), against a
quasi-reference read from the Word file itself, independent of Claude:

<!-- rag-table src="rag-2026-10-17-conversion-bc" rows="scores" where="group=docx-whole" cols="label=Tool;text:.2f=Text;words:.2f=Words;headings:.2f=Headings;levels:.2f=Levels;tables:.2f=Tables;structure:.2f=Structure;images_n:.2f=Images;images_pos:.2f=Images in place" -->
| Tool | Text | Words | Headings | Levels | Tables | Structure | Images | Images in place |
|---|---|---|---|---|---|---|---|---|
| Claude Sonnet 5.5 | 0.90 | 0.97 | 0.65 | 0.65 | 0.70 | 0.20 | 0.86 | 0.60 |
| docling 0.4.0 | 0.64 | 0.88 | 0.56 | 0.29 | 0.30 | 0.09 | 0.68 | 0.28 |
| docling 0.5.0 | 0.99 | 0.99 | 0.79 | 1.00 | 0.99 | 0.97 | 0.49 | 0.42 |
| docling 0.4.0, office: native | 0.99 | 0.99 | 0.79 | 1.00 | 0.99 | 0.97 | 0.49 | 0.42 |
| Kreuzberg 4.10.4 | 0.99 | 1.00 | 0.98 | 0.29 | 0.93 | 1.00 | 0.33 | 0.24 |
| MarkItDown 0.1.8 | 0.98 | 0.99 | 0.79 | 1.00 | 0.91 | 0.90 | 0.96 | 0.94 |
| pandoc 3.11 | 0.98 | 0.99 | 0.79 | 1.00 | 0.99 | 1.00 | 0.96 | 0.94 |
<!-- /rag-table -->

**Arabic** (scope C, 2 pages), from the PDF and from the original file:

<!-- rag-table src="rag-2026-10-17-conversion-bc" rows="scores" where="group=arabic" cols="label=Tool;text:.2f=Text;words:.2f=Words;order:.2f=Order;images_pos:.2f=Images in place" -->
| Tool | Text | Words | Order | Images in place |
|---|---|---|---|---|
| Claude Sonnet 5.5 | 0.90 | 0.99 | 1.00 | 0.76 |
| docling 0.4.0 | 0.30 | 0.61 | — | 0.06 |
| docling 0.5.0 | 0.31 | 0.63 | — | 0.06 |
| docling 0.4.0 + OCR | 0.30 | 0.61 | — | 0.06 |
| docling 0.4.0, docling-parse | 0.64 | 0.85 | 1.00 | 0.24 |
| dots.ocr | 0.88 | 0.95 | 1.00 | 0.33 |
| GLM-OCR | 0.35 | 0.19 | — | 0.67 |
| granite-docling | 0.28 | 0.34 | 1.00 | 0.64 |
| Kreuzberg 4.10.4 | 0.33 | 0.78 | — | 0.06 |
| Marker 2.0.0 | 0.81 | 0.82 | 1.00 | 0.27 |
| MarkItDown 0.1.8 | 0.23 | 0.06 | — | 0.00 |
| MinerU 3.4.5 | 0.39 | 0.16 | 1.00 | 0.30 |
| MinerU 3.4.5 VLM | 0.81 | 0.68 | 1.00 | 0.61 |
| olmOCR-2 | 0.82 | 0.87 | 1.00 | 0.00 |
| OvisOCR2 | 0.69 | 0.54 | — | 0.09 |
| PaddleOCR-VL-1.6 | 0.80 | 0.79 | 1.00 | 0.67 |
| Claude Sonnet 5.5 (whole manuals, page by page) | 0.99 | 0.99 | 1.00 | 0.91 |
| docling 0.4.0 (original file) | 0.26 | 0.57 | — | 0.03 |
| docling 0.5.0 (original file) | 1.00 | 1.00 | 1.00 | 0.42 |
| docling 0.4.0, office: native (original file) | 1.00 | 1.00 | 1.00 | 0.42 |
| Kreuzberg 4.10.4 (original file) | 0.99 | 1.00 | 1.00 | 0.82 |
| MarkItDown 0.1.8 (original file) | 0.99 | 1.00 | 1.00 | 1.00 |
| pandoc 3.11 (original file) | 1.00 | 1.00 | 1.00 | 1.00 |
<!-- /rag-table -->

**Slides** (scope B), text of 3 slides read from the original file, and
the speaker notes of the 5 decks:

<!-- rag-table src="rag-2026-10-17-conversion-bc" rows="scores" where="group=slides;native=True" cols="label=Tool;text:.2f=Text;words:.2f=Words;headings:.2f=Headings;order:.2f=Order" -->
| Tool | Text | Words | Headings | Order |
|---|---|---|---|---|
| docling 0.4.0 (original file) | 0.93 | 0.96 | 0.29 | 1.00 |
| docling 0.5.0 (original file) | 0.93 | 0.96 | 0.29 | 1.00 |
| Kreuzberg 4.10.4 (original file) | 0.98 | 1.00 | 0.40 | 1.00 |
| MarkItDown 0.1.8 (original file) | 0.85 | 0.89 | 0.38 | 1.00 |
| pandoc 3.11 (original file) | 1.00 | 1.00 | 0.40 | 1.00 |
<!-- /rag-table -->

<!-- rag-table src="rag-2026-10-17-conversion-bc" rows="scores" where="group=slides-notes" cols="label=Tool;n=Decks;notes:.2f=Speaker notes kept" -->
| Tool | Decks | Speaker notes kept |
|---|---|---|
| docling 0.4.0 | 5 | 1.00 |
| docling 0.5.0 | 5 | 1.00 |
| Kreuzberg 4.10.4 | 5 | 0.00 |
| MarkItDown 0.1.8 | 5 | 1.00 |
| pandoc 3.11 | 5 | 0.00 |
<!-- /rag-table -->

**Spreadsheets** (scope B, 2 files): F1 on the cells, share of the values
found, sheets with the right rows and columns:

<!-- rag-table src="rag-2026-10-17-conversion-bc" rows="scores" where="group=xlsx" cols="label=Tool;n=Files;cells:.2f=Cells;content:.2f=Values;structure:.2f=Structure" -->
| Tool | Files | Cells | Values | Structure |
|---|---|---|---|---|
| docling 0.4.0 | 2 | 0.99 | 0.99 | 0.71 |
| docling 0.5.0 | 2 | 0.99 | 0.99 | 0.71 |
| Kreuzberg 4.10.4 | 2 | 0.99 | 0.98 | 0.94 |
| MarkItDown 0.1.8 | 2 | 0.83 | 0.84 | 0.94 |
| pandoc 3.11 | 1 | 1.00 | 0.99 | 0.91 |
<!-- /rag-table -->

**Time**, seconds per page: single pages (mean, then median and maximum),
whole PDFs and original files (LibreOffice included where it converts
first), peak memory of the container. GPU models one page at a time; on
whole PDFs, in batches, they take 1.1-1.6 s a page.

<!-- rag-table src="rag-2026-10-17-conversion-bc" rows="timings" cols="label=Tool;where=Where;s_per_page:.2f=s per page;median_max=Median / max;whole_pdf_s_per_page:.2f=Whole PDFs;originals_s_per_page:.2f=Original files;peak_rss_mib:int=Peak MiB" -->
| Tool | Where | s per page | Median / max | Whole PDFs | Original files | Peak MiB |
|---|---|---|---|---|---|---|
| docling 0.4.0 | CPU | 1.73 | 0.95 / 6.27 | 1.59 | 1.47 | 4,469 |
| docling 0.4.0 + OCR | CPU | 5.90 | 5.11 / 12.65 | 6.56 | — | 3,788 |
| docling 0.4.0, docling-parse | CPU | 1.62 | 0.81 / 5.99 | 1.83 | — | 4,315 |
| docling 0.4.0, office: native | CPU | — | — | — | 1.62 | 1,578 |
| MarkItDown 0.1.8 | CPU | 0.15 | 0.14 / 0.36 | 0.26 | 0.07 | 554 |
| Kreuzberg 4.10.4 | CPU | 0.48 | 0.06 / 3.16 | 0.19 | 0.09 | 1,980 |
| MinerU 3.4.5 | CPU | 4.92 | 4.65 / 11.26 | 2.77 | — | 4,773 |
| pandoc 3.11 | CPU | — | — | — | 0.04 | 283 |
| granite-docling | GPU | 2.30 | — | — | — | — |
| GLM-OCR | GPU | 4.10 | — | — | — | — |
| MinerU 3.4.5 VLM | GPU | 4.70 | — | — | — | — |
| OvisOCR2 | GPU | 4.80 | — | — | — | — |
| Marker 2.0.0 | GPU | 5.00 | — | — | — | — |
| PaddleOCR-VL-1.6 | GPU | 7.70 | — | — | — | — |
| dots.ocr | GPU | 20.00 | — | — | — | — |
| olmOCR-2 | GPU | 23.00 | — | — | — | — |
<!-- /rag-table -->

What it says:

- **Word: read the file, not its PDF.** The native readers (pandoc,
  MarkItDown, docling with `office: native`, Kreuzberg) keep 0.98-0.99 of
  the text and 0.91-0.99 of the table cells; pandoc and MarkItDown also
  put 0.94 of the images in place (docling 0.42). Through the PDF docling
  keeps 0.64 of the text and 0.28 of the images in place. A hosted model
  reading the PDF (Claude Sonnet: text 0.90, tables 0.70) does not beat
  the native readers. docling 0.5.0 therefore reads Word natively by
  default (`office: auto`) and goes through the PDF only for a document
  where a third of the figures carry drawings on top (arrows, callouts),
  which the PDF keeps whole.
- **Text inside figures.** A table of pictograms is one figure for docling,
  and its labels were lost (page C-10, text 0.06). With `picture_text`
  the text the PDF holds inside a figure comes out under it: 0.79, all 18
  labels.
- **Scans**: the best OCR vision models (olmOCR-2, dots.ocr, PaddleOCR-VL,
  GLM-OCR) read 0.98-1.00 of the text, against 0.89-0.90 for docling with
  OCR, MinerU on the CPU and Kreuzberg. dots.ocr and PaddleOCR-VL also
  keep the heading levels and drop page headers and footers; docling with
  OCR keeps them (clean 0.46).
- **Tables in text PDFs**: PaddleOCR-VL, MinerU VLM, GLM-OCR and OvisOCR2
  get the cells right (1.00 against 0.88 for docling); MinerU on the CPU
  also does (0.99), and gets the heading levels right where docling does
  not (0.80 against 0.27). MarkItDown and Kreuzberg lose the tables.
- **Arabic from a PDF**: every reader of the text layer reverses or loses
  the words; dots.ocr is the best of the OCR models there. From the
  original file every tool that reads it natively gets 0.99-1.00 (docling
  0.4.0 still went through a PDF). Chinese and Korean: most tools at 0.85
  or more of the text, with the right fonts in the container.
- **Slides**: only docling and MarkItDown keep the speaker notes; none of
  the native readers places the slide images.
- **Spreadsheets**: nearly every cell is right for every tool; Kreuzberg
  and MarkItDown keep the shape of the sheets better, MarkItDown writes
  `NaN` and `Unnamed` in empty cells.
- **granite-docling** (docling's own VLM pipeline) is weak here (text
  0.40-0.68, tables lost, a scan on which it repeated itself without
  end); **olmOCR-2** reads text very well but gives no headings or
  figures.
- **Licenses** decide too: Marker is a yardstick only (its weights forbid
  commercial use above a revenue threshold and competing products);
  MinerU's CPU models are AGPL-3.0; GLM-OCR's SDK pulls in an AGPL
  library; dots.ocr adds use restrictions to its MIT license.
  PaddleOCR-VL, MinerU2.5-Pro and OvisOCR2 are Apache-2.0.

**After the benchmark.** docling 0.5.1 takes LibreOffice 26.8 instead of
25.2, which grew in memory without end on two old .doc files of scope C,
and limits its memory. On 11 test documents against 0.5.0, the .docx,
.pptx and .xlsx files come out identical to the byte; in the .doc files 4
to 41 lines change with the same text (a caption a line lower, a bold run
wider or narrower, 30 figures counted instead of 28, the same `office:
auto` choice), and a .doc takes 15-70 s instead of 40-135 s. docling
0.5.2 (the MCP SDK 2) and 0.5.3 (docling 2.133.0) give the same markdown
as 0.5.1 on the same documents.

### The OCR plugin (2026-10-18)

**Choice: for scans and hard PDFs, MinerU2.5 (1.2B, Apache-2.0) through
the ocr plugin 0.1.0, served by llama.cpp's `llama-server` on the GPU
host; docling stays the default.** A document goes to the OCR when half of
its pages or more have no text, or when the pipeline says so; while the
model's server is off, docling reads a scan with its own OCR and the note
is marked to be read again, which a pipeline does once the server answers.

MinerU2.5 was among the best models of the
[document converter](#document-converter-2026-10-17) benchmark and is the
one that does layout and content in a single model of 1.2B. The plugin
does not use the MinerU program, which has terms of its own: it asks the
model for a page's blocks through the model's client, mineru-vl-utils
(Apache-2.0), and writes the markdown itself. Measured on the same 30
pages with the same script:

<!-- rag-table src="rag-2026-10-18-ocr" rows="tools" cols="label=Tool;where=Where;what=What;license=License" -->
| Tool | Where | What | License |
|---|---|---|---|
| ocr 0.1.0 | GPU | the ocr plugin 0.1.0: MinerU2.5-Pro-2605 (1.2B, GGUF Q8_0 with its projector) on llama-server, through the client mineru-vl-utils 2.0.5; the markdown written by the plugin | plugin MIT; weights and client Apache-2.0 |
| MinerU 3.4.5 VLM, vLLM | GPU | the MinerU program on the same model, original weights on vLLM (the 2026-10-17 benchmark) | weights Apache-2.0; program with conditions of its own |
| MinerU 3.4.5 VLM, llama-server | GPU | the MinerU program on the GGUF the plugin uses | as above |
| docling 0.5.0 | CPU | the default converter, without OCR | MIT; models CDLA-Permissive-2.0, Apache-2.0, MIT |
| docling 0.4.0 + OCR | CPU | docling with its own OCR (RapidOCR, PP-OCR models): what a scan gets while the OCR model's server is off | as docling |
<!-- /rag-table -->

Scans (5 pages):

<!-- rag-table src="rag-2026-10-18-ocr" rows="scores" where="group=scan" cols="label=Tool;text:.2f=Text;words:.2f=Words;headings:.2f=Headings;levels:.2f=Levels;order:.2f=Order;clean:.2f=Clean" -->
| Tool | Text | Words | Headings | Levels | Order | Clean |
|---|---|---|---|---|---|---|
| ocr 0.1.0 | 0.93 | 0.96 | 1.00 | 0.50 | 1.00 | 0.54 |
| MinerU 3.4.5 VLM, vLLM | 0.92 | 0.96 | 1.00 | 0.50 | 1.00 | 0.54 |
| MinerU 3.4.5 VLM, llama-server | 0.92 | 0.96 | 1.00 | 0.50 | 1.00 | 0.54 |
| docling 0.5.0 | 0.00 | 0.00 | 0.00 | — | — | 1.00 |
| docling 0.4.0 + OCR | 0.89 | 0.91 | 1.00 | 0.50 | 0.97 | 0.46 |
<!-- /rag-table -->

Text PDFs (9 pages):

<!-- rag-table src="rag-2026-10-18-ocr" rows="scores" where="group=text-pdf" cols="label=Tool;text:.2f=Text;headings:.2f=Headings;levels:.2f=Levels;tables:.2f=Tables;structure:.2f=Structure;images_n:.2f=Images;images_pos:.2f=Images in place;clean:.2f=Clean" -->
| Tool | Text | Headings | Levels | Tables | Structure | Images | Images in place | Clean |
|---|---|---|---|---|---|---|---|---|
| ocr 0.1.0 | 0.99 | 0.67 | 0.33 | 1.00 | 1.00 | 0.00 | 0.00 | 1.00 |
| MinerU 3.4.5 VLM, vLLM | 0.98 | 0.67 | 0.33 | 1.00 | 1.00 | 0.00 | 0.00 | 1.00 |
| MinerU 3.4.5 VLM, llama-server | 0.98 | 0.67 | 0.33 | 1.00 | 1.00 | 0.00 | 0.00 | 1.00 |
| docling 0.5.0 | 0.97 | 1.00 | 0.27 | 0.88 | 0.90 | 1.00 | 0.67 | 1.00 |
| docling 0.4.0 + OCR | 0.97 | 1.00 | 0.27 | 0.88 | 0.90 | 1.00 | 0.67 | 1.00 |
<!-- /rag-table -->

Arabic (2 pages, from the PDF):

<!-- rag-table src="rag-2026-10-18-ocr" rows="scores" where="group=arabic" cols="label=Tool;text:.2f=Text;words:.2f=Words;tables:.2f=Tables;images_pos:.2f=Images in place" -->
| Tool | Text | Words | Tables | Images in place |
|---|---|---|---|---|
| ocr 0.1.0 | 0.78 | 0.73 | 0.66 | 0.64 |
| MinerU 3.4.5 VLM, vLLM | 0.81 | 0.68 | 0.73 | 0.61 |
| MinerU 3.4.5 VLM, llama-server | 0.78 | 0.72 | 0.65 | 0.61 |
| docling 0.5.0 | 0.31 | 0.63 | 0.00 | 0.06 |
| docling 0.4.0 + OCR | 0.30 | 0.61 | 0.00 | 0.06 |
<!-- /rag-table -->

<!-- rag-table src="rag-2026-10-18-ocr" rows="timings" cols="label=Tool;where=Where;s_per_page:.2f=s per page;median_max=Median / max;note=Note" -->
| Tool | Where | s per page | Median / max | Note |
|---|---|---|---|---|
| ocr 0.1.0 | GPU | 4.41 | 4.54 / 7.27 | a page per call, the blocks of a page 4 at a time; 2.0-2.1 GB of VRAM with 4 slots and 32k of context |
<!-- /rag-table -->

Then scope B again: its 2 scanned PDFs (every page without text, so to
the OCR by the rule) and its 16-page PDF of tables and charts (forced)
converted by the plugin, cut again (the paragraphs that did not change
kept their version), and the 119 questions answered and judged by the
two local judges:

<!-- rag-table src="rag-2026-10-18-ocr" rows="answers_b.variants" cols="label=Documents;score:.2f=Score;score_gemma:.2f=gemma4;score_qwen:.2f=qwen3;good:%=Good;wrong:%=Wrong;invented:%=Invented;precise:.2f=Precise;broad:.2f=Broad;out_of_scope:.1f=No answer;risk:.2f=Risk assessment" -->
| Documents | Score | gemma4 | qwen3 | Good | Wrong | Invented | Precise | Broad | No answer | Risk assessment |
|---|---|---|---|---|---|---|---|---|---|---|
| docling | 8.83 | 8.68 | 8.98 | 92% | 3% | 0% | 8.86 | 7.72 | 10.0 | 4.88 |
| **ocr** | 8.89 | 8.69 | 9.08 | 92% | 3% | 0% | 8.97 | 7.65 | 10.0 | 7.06 |
<!-- /rag-table -->

- **On the pages, the plugin reads as the MinerU program** on the same
  model, within a few hundredths: its own markdown loses nothing.
- **Risk assessment goes from 4.9 to 7.1** on 8 questions. Two go from
  wrong to good (−2.5 to 8.5, 2.0 to 9.0), both on tables docling had
  flattened: the right document was among the sources before as well,
  without the value. The question still wrong is a miss of the search:
  the expected document is not among the sources with either conversion.
- The other topics move by a few tenths either way: one run, within the
  noise. The whole score, 8.89 against 8.83, is the gain of one topic.
- **The card is shared**: with the OCR model's server on (2.0-2.1 GB),
  the chat's embedding model no longer stays in the 16 GB, and an answer
  takes 11-23 s instead of 4. A smaller KV cache for the answer model
  (`q8_0`) frees only 0.3 GB, and Ollama keeps about 2 GB more than it
  predicts for its models: no setting of the two servers keeps them
  together. The OCR server is on at night, from 1 to 6, and a pipeline
  reads again the scans docling read during the day.
- What the model does not do: number the heading levels (it has three
  kinds of title), find the pictures of a text PDF (docling finds them),
  join a table cut by a page's end.

### ViDoRe V3 from the images of its pages (2026-11-20)

**Choice: for documents the OCR plugin reads and a small model answers
from, `tables: markdown` (ocr 0.2.0); charts stay pictures.** The hr
corpus of ViDoRe V3 (14 public reports, 1,110 pages) read again from the
dataset's page images by the ocr plugin, made into notes as the dataset's
text is, and indexed and answered with the reference configuration; the
OCR notes in collections of their own, hr only.

The text, page by page against the dataset's markdown (the share of a
page's distinct words):

<!-- rag-table src="rag-2026-11-20-ocr-vidore-hr" rows="results.text" cols="pages:int=Pages;words_found_median:%=Dataset's words the OCR finds (median);words_in_dataset_median:%=OCR's words in the dataset (median);empty_pages_dataset:int=Empty pages, dataset;empty_pages_ocr:int=Empty pages, OCR;seconds_per_page_median:.1f=s per page" -->
| Pages | Dataset's words the OCR finds (median) | OCR's words in the dataset (median) | Empty pages, dataset | Empty pages, OCR | s per page |
|---|---|---|---|---|---|
| 1,110 | 91% | 98% | 12 | 28 | 4.7 |
<!-- /rag-table -->

The search, on every hr question in its six languages:

<!-- rag-table src="rag-2026-11-20-ocr-vidore-hr" rows="results.search" cols="index=Index;measure=Measure;questions:int=Questions;dataset_cos:.1f=Dataset;ocr_cos:.1f=OCR;dataset_rr:.1f=Dataset + reranker;ocr_rr:.1f=OCR + reranker" -->
| Index | Measure | Questions | Dataset | OCR | Dataset + reranker | OCR + reranker |
|---|---|---|---|---|---|---|
| paragraphs | NDCG@10 | 1,908 | 54.2 | 55.5 | 57.3 | 58.0 |
| paragraphs | recall@10 | 1,908 | 59.1 | 61.1 | 61.5 | 62.0 |
| paragraphs | MRR@10 | 1,908 | 66.5 | 66.9 | 69.5 | 70.3 |
| whole pages | NDCG@10 | 1,908 | 51.4 | 51.1 | 52.2 | 53.1 |
| whole pages | recall@10 | 1,908 | 55.9 | 55.9 | 57.4 | 57.8 |
| whole pages | MRR@10 | 1,908 | 64.7 | 63.0 | 63.7 | 64.4 |
<!-- /rag-table -->

The answers, on the 150 hr questions of the reference sample, by what the
relevant pages hold:

<!-- rag-table src="rag-2026-11-20-ocr-vidore-hr" rows="results.answers_by_content" cols="content=Content;questions:int=Questions;dataset:.2f=Dataset;ocr_html:.2f=OCR" -->
| Content | Questions | Dataset | OCR |
|---|---|---|---|
| Text | 150 | 6.02 | 5.24 |
| Table | 48 | 4.06 | 1.82 |
| Chart | 42 | 3.85 | 2.87 |
| Infographic | 18 | 7.61 | 7.28 |
<!-- /rag-table -->

Then the tables written as grids (a spanned cell's text in every place it
covers, the rule of `tables: markdown`), and the charts as tables too
(`charts: table`), each on its questions:

<!-- rag-table src="rag-2026-11-20-ocr-vidore-hr" rows="results.answers" bold="documents" cols="set=Questions;documents=Documents;answers:int=Answers;score:.2f=Score;score_gemma:.2f=gemma4;score_qwen:.2f=qwen3;good:%=Good;wrong:%=Wrong" -->
| Questions | Documents | Answers | Score | gemma4 | qwen3 | Good | Wrong |
|---|---|---|---|---|---|---|---|
| all 150 questions | the dataset's markdown | 150 | 6.02 | 5.71 | 6.32 | 63% | 10% |
| all 150 questions | OCR, tables in HTML | 150 | 5.24 | 4.72 | 5.75 | 57% | 15% |
| tables, no chart (24) | the dataset's markdown | 24 | 5.94 | 6.04 | 5.83 | 67% | 4% |
| tables, no chart (24) | OCR, tables in HTML | 24 | 3.15 | 2.25 | 4.04 | 58% | 29% |
| tables, no chart (24) | **OCR, tables as markdown grids** | 24 | 5.48 | 5.75 | 5.21 | 67% | 12% |
| tables with a chart (24) | the dataset's markdown | 24 | 2.19 | 0.38 | 4.00 | 4% | 12% |
| tables with a chart (24) | OCR, tables in HTML | 24 | 0.50 | -1.17 | 2.17 | 0% | 38% |
| tables with a chart (24) | OCR, tables as markdown grids | 24 | 0.54 | -0.42 | 1.50 | 4% | 46% |
| charts (42) | the dataset's markdown | 42 | 3.85 | 2.62 | 5.07 | 31% | 12% |
| charts (42) | OCR, tables in HTML | 42 | 2.87 | 2.00 | 3.74 | 29% | 26% |
| charts (42) | OCR, tables as markdown grids | 42 | 3.10 | 2.45 | 3.74 | 33% | 29% |
| charts (42) | OCR, tables as grids, charts as tables | 42 | 2.81 | 1.19 | 4.43 | 29% | 21% |
<!-- /rag-table -->

- **The search holds.** The OCR's text finds the relevant pages as well
  as the dataset's, a little better on paragraphs (55.5 against 54.2, with
  the reranker 58.0 against 57.3); its collections hold hr only, which
  leaves fewer pages to confuse.
- **The answers lose on tables.** The OCR reads a table's numbers right,
  but writes a table with spanned cells in HTML on one line: with a header
  on two levels the 12B model takes the wrong column. As grids, the
  questions on tables without a chart score 5.48 against 3.15, and the
  dataset's markdown 5.94; the wrong answers go from 29% to 12%.
- **Charts are the gap.** With `charts: image` their text is not in the
  note. `charts: table` gives their data as the model estimates it
  (`~17.2`), and the answers do not gain: 7 better, 8 worse, 27 the same
  (2.81 against 3.10).
- **What the pilot fixed in the plugin** (ocr 0.2.0): `tables: markdown`;
  a blank page with 5 dark pixels of 3.9 million failed the conversion
  and is an empty page now; a chart whose four rows the model repeated
  186 times (20,102 characters) comes out at 3,085, with a warning.

### Images in the chunks of a manual (2026-10-19)

**Choice: the description of an image goes into the paragraph of the
text it illustrates (`media_paragraphs: join` of `note.sections`), an
icon keeps the first sentence of its description after its label the
first time it is in a document (`icon_descriptions: first`), and the bot
of scope C reranks 40 candidates instead of 20.** Scope C, the 277
questions of the [corpora](#corpora) and 20 on the figures, answered by
the bot of scope C (it reads the language and the revision a question
asks for, filters by them and falls back to Italian and English) and
judged by the two local judges. The 2,360 images of the 29 manuals were
described as in scope A, each in the language of its manual: 1,420
figures by Qwen3-VL-8B FP8 at 1 MP in 30 minutes, 940 icons by Gemma 4
12B in 10 minutes, on vLLM. Each variant changes one thing from the one
above it.

<!-- rag-table src="rag-2026-10-19-answers-c" rows="results.variants" cols="label=Variant;score:.2f=Score;good:%=Good;wrong:%=Wrong;dont_know:%=Not found;section:%=Section;precise:.2f=Precise;broad:.2f=Broad;models:.2f=Models;missing_language:.2f=No manual;family:.2f=Family" -->
| Variant | Score | Good | Wrong | Not found | Section | Precise | Broad | Models | No manual | Family |
|---|---|---|---|---|---|---|---|---|---|---|
| no image descriptions, 20 candidates | 7.80 | 79% | 6% | 3% | 80% | 8.23 | 7.03 | 7.60 | 9.00 | 8.05 |
| descriptions as paragraphs of their own, 20 candidates | 7.28 | 75% | 6% | 8% | 77% | 7.72 | 6.39 | 4.40 | 7.30 | 7.60 |
| descriptions as paragraphs of their own, 40 candidates | 7.67 | 78% | 5% | 5% | 81% | 8.35 | 6.19 | 8.52 | 7.30 | 7.15 |
| descriptions in their text's paragraph | 7.85 | 79% | 5% | 5% | 81% | 8.40 | 6.70 | 8.56 | 8.65 | 8.00 |
| **and the icons described** | 7.86 | 80% | 5% | 5% | 81% | 8.47 | 6.56 | 8.56 | 7.00 | 8.30 |
<!-- /rag-table -->

*Section*: the expected section among those cited. *Models*: 24
questions on data that differ between models, asked with the scope of
three models. *No manual*: 10 questions in German, a language without
manuals, answered from the Italian and English ones. *Family*: 10
questions without a model.

The 20 questions on the figures: 4 on details that the text leaves to
the drawing, 6 on safety pictograms described by sight, whose meaning
is in the manual's table of symbols; each in Italian and in English.
Without descriptions the bot read the index as it was before them, with
40 candidates.

<!-- rag-table src="rag-2026-10-19-answers-c" rows="results.figures" cols="label=Variant;score:.2f=Score;details:.2f=Details (8);pictograms:.2f=Pictograms (12);dont_know:%=Not found;wrong:%=Wrong" -->
| Variant | Score | Details (8) | Pictograms (12) | Not found | Wrong |
|---|---|---|---|---|---|
| no image descriptions, 40 candidates | 3.75 | 2.50 | 4.58 | 10% | 20% |
| descriptions as paragraphs of their own, 40 candidates | 4.12 | 4.06 | 4.17 | 25% | 20% |
| descriptions in their text's paragraph | 4.80 | 5.75 | 4.17 | 25% | 10% |
| **and the icons described** | 8.12 | 5.38 | 9.96 | 0% | 5% |
<!-- /rag-table -->

By language, the 30 questions translated (29 in Croatian); *judges
apart*, the mean gap between the scores of the two judges in the last
variant:

<!-- rag-table src="rag-2026-10-19-answers-c" rows="results.by_language" cols="language=Language;questions=Questions;none:.2f=No descriptions;own_20:.2f=Own paragraphs, 20;own_40:.2f=Own paragraphs, 40;joined:.2f=Joined;icons:.2f=Icons described;judges_gap:.2f=Judges apart" -->
| Language | Questions | No descriptions | Own paragraphs, 20 | Own paragraphs, 40 | Joined | Icons described | Judges apart |
|---|---|---|---|---|---|---|---|
| IT | 30 | 7.98 | 7.48 | 7.83 | 7.67 | 7.88 | 0.83 |
| EN | 30 | 8.05 | 8.00 | 7.62 | 8.02 | 8.08 | 0.83 |
| ES | 30 | 8.05 | 7.93 | 8.17 | 7.70 | 7.68 | 1.70 |
| FR | 30 | 7.92 | 7.60 | 8.12 | 8.37 | 8.58 | 0.90 |
| PT | 30 | 7.57 | 8.07 | 8.03 | 8.40 | 7.85 | 1.23 |
| HR | 29 | 7.88 | 6.97 | 7.14 | 7.17 | 7.10 | 3.17 |
| SL | 30 | 7.18 | 6.95 | 6.67 | 7.18 | 7.38 | 1.70 |
<!-- /rag-table -->

- **Descriptions as paragraphs of their own crowd the candidates.** A
  manual puts its figures on lines of their own (assembly steps,
  exploded views, parts), and each became a paragraph: 1,556 of 9,063.
  Their cosine with a question beats the technical tables, which leave
  the 20 candidates of the reranker, though the reranker gives those
  descriptions about 0.01: on the data that differ between models the
  score falls from 7.60 to 4.40, with a quarter of "not found". 40
  candidates bring the tables back (8.52, the expected section cited in
  every answer), not the broad questions, the family or German.
- **Joined, a description weighs with its text.** The paragraphs go back
  to 7,507; the whole benchmark is at the level without descriptions,
  the questions on models above it, and the details of the figures go
  from 2.50 to 5.75. The sections, and the parts of a long one, are the
  same with the rule or without it, so a pipeline that cuts the sections
  again to answer finds the parents of the paragraphs.
- **An icon needs what it looks like.** In a table of symbols each
  pictogram is an icon beside its meaning, and its label, written by the
  model that described it, says that meaning again. A question that
  describes the symbol by sight finds none of its own words there: with
  the labels alone the model answered "not found" to 5 of the 12, against
  2 without descriptions. With the first sentence of the description
  after the label, the first time the icon is in the document, it
  answered all 12: 9.96. An icon repeated beside every warning keeps its
  label alone after the first time, so its description does not weigh on
  every paragraph that shows it. On the 277 questions the icons described
  cost nothing (7.86 against 7.85). German drops from 8.65 to 7.00 on two
  questions of ten: one is a miss of the search, a neighbouring
  procedure found instead of the one asked (8.5 to −5.0), with no
  described icon among its sources; the other is wrong with either rule (−1.0 and
  −3.0).
- **Measured on scope C only.** The wiki of scope A keeps its images as
  paragraphs of their own and its icons with their labels, as measured
  there, until the two rules are measured on it.
- The 277 questions come from the text: they measure what the
  descriptions cost. The 20 on the figures measure what they bring, on a
  small sample: one question from 0 to 10 moves the mean by half a point.

## History of the choices

| Date | Step | Choice | Benchmark |
|---|---|---|---|
| 2026-10-14 | embedding | Qwen3-Embedding-8B on Ollama | [embedding model](#embedding-model-2026-10-12) |
| 2026-10-14 | image descriptions | screenshots Qwen3-VL-8B FP8 at 1 MP, icons Gemma 4 12B, on vLLM | [image descriptions](#image-descriptions-2026-10-14) |
| 2026-10-15 | chunks and store | paragraphs only, 2048 numbers, Qdrant with `ef` 128 | [chunk level, vector size and index](#chunk-level-vector-size-and-index-2026-10-15) |
| 2026-10-15 | reranker | bge-reranker-v2-m3, 20 candidates, no title | [reranker](#reranker-2026-10-15) |
| 2026-10-16 | answer | the section as context, k 5, `gemma4:12b` with 12,288 tokens, no threshold, images in place | [the answer](#the-answer-context-k-and-model-2026-10-16) |
| 2026-10-17 | converter | docling 0.5.0 with `office: auto` and `picture_text`; an OCR vision model for scans still to pick | [document converter](#document-converter-2026-10-17) |
| 2026-10-18 | converter | scans and hard PDFs: MinerU2.5 through the ocr plugin 0.1.0, from half of a document's pages without text or when the pipeline says so; docling for the rest | [the OCR plugin](#the-ocr-plugin-2026-10-18) |
| 2026-10-18 | reranker, scope C | 40 candidates in the bot of scope C, whose images are described | [images in the chunks of a manual](#images-in-the-chunks-of-a-manual-2026-10-19) |
| 2026-10-19 | images in the chunks, scope C | a figure's description in the paragraph of its text (`media_paragraphs: join`); an icon's label followed by the first sentence of its description, the first time (`icon_descriptions: first`) | [images in the chunks of a manual](#images-in-the-chunks-of-a-manual-2026-10-19) |
| 2026-11-20 | reranker | bge-reranker-v2-m3 stays; Qwen3-Reranker-4B is the one to add for an index of whole pages | [a reranker for long pages](#a-reranker-for-long-pages-2026-11-20) |
| 2026-11-20 | converter | the ocr plugin's tables as markdown grids (`tables: markdown`, ocr 0.2.0) for a small answer model; charts as pictures | [ViDoRe V3 from the images of its pages](#vidore-v3-from-the-images-of-its-pages-2026-11-20) |

When a release changes one of these defaults, the benchmarks it touches
are run again before it is published, and the new numbers are added here
with the date and the versions; the old ones stay.

## What comes next

- **Scope C in its other languages and families**: no question asks
  about the Chinese manual of the family measured here, and the
  collection holds Arabic, Russian, Greek and Korean manuals not yet
  imported.
- **Charts**: neither the dataset's text nor the OCR gives a chart's
  values as the document's own table would, and the answers on charts
  score lowest; a model that reads a chart's figures, or the table a
  report usually has in an annex, linked to its chart.
- **Qwen3-Reranker-4B on the answers**: measured on the search; its effect
  on the answers of an index of whole pages is still to measure.
- **Other people's results.** Once the JSON format of `bench/results/` is
  stable, a place for the numbers of other configurations, hardware and
  pipelines.

## Limits

- Three private corpora with answers, whose numbers cannot be checked
  from outside; the public one, ViDoRe V3, can be run again with the same
  tools.
- Generated questions: the questions of scope A were written by Qwen3
  models from the documents, the family of the embedding model: a possible
  advantage to keep in mind.
- The questions of scopes B and C were written by Claude from the
  documents, the questions on the figures of scope C by the same Claude
  that set up the benchmark; the answers and the judges are local models.
- The local judges agree less in Croatian and Slovenian than in the other
  languages: over the five runs of scope C a mean gap of 2.0-3.2 points
  in Croatian and 1.6-2.4 in Slovenian, 0.5-1.8 in the others. The
  scores of those two languages are the least sure.
- One run per configuration, one card, one answer model family at a time.
- The conversion reference is a model's transcription, partly circular for
  the Claude rows; the Word figures use an independent quasi-reference.
