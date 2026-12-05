# 初始种子信源

本文件记录 `internal/store/default_seed.go` 中 `defaultSourcesSpec()` 的 36 个初始种子信源，供核对地址、抓取方式与停用状态。2026-12-05 已在部署服务器上用采集器实际抓取路径复核一遍。

## 抓取方式

| 方式 | 说明 |
|---|---|
| `rss` | RSS 2.0、RSS 1.0（RDF）与 Atom；采集器按根元素自动识别 |
| `web_list` | 页面列表适配器，按 `list_selector` 提取链接后抓取正文 |
| `json` | JSON API，按 `config` 中的字段映射提取 |

所有信源默认启用。采集器对抓取失败做 3 次指数退避重试：`403`、`408`、`425`、`429`、`500`、`502`、`503`、`504` 与网络错误可重试；网页列表首页额外把 `404` 视为可重试（反爬风控会在采集高峰返回 404）。

## 种子清单

| 名称 | 方式 | 地址 | 级别 | 间隔（分钟） | 日限 | 状态 |
|---|---|---|---|---|---|---|
| OpenAI News | rss | https://openai.com/news/rss.xml | 1 | 60 | 30 | 启用 |
| Google DeepMind Blog | rss | https://deepmind.google/blog/rss.xml | 1 | 60 | 30 | 启用 |
| Google Research Blog | rss | https://research.google/blog/rss/ | 1 | 60 | 30 | 启用 |
| Hugging Face Blog | rss | https://huggingface.co/blog/feed.xml | 1 | 60 | 30 | 启用 |
| NVIDIA Blog | rss | https://blogs.nvidia.com/feed/ | 1 | 60 | 30 | 启用 |
| GitHub AI & ML Blog | rss | https://github.blog/ai-and-ml/feed/ | 1 | 60 | 30 | 启用 |
| Mistral AI | rss | https://mistral.ai/news/rss | 1 | 60 | 30 | 启用（2026-12-05 由 `/news/rss.xml` 修正，旧地址 404） |
| Berkeley AI Research | rss | https://bair.berkeley.edu/blog/feed.xml | 1 | 120 | 20 | 启用 |
| The Verge AI | rss | https://www.theverge.com/rss/ai-artificial-intelligence/index.xml | 3 | 60 | 40 | 启用 |
| Ars Technica AI | rss | https://feeds.arstechnica.com/arstechnica/technology-lab | 3 | 60 | 40 | 启用 |
| TechCrunch AI | rss | https://techcrunch.com/category/artificial-intelligence/feed/ | 3 | 60 | 40 | 启用 |
| MIT Technology Review AI | rss | https://www.technologyreview.com/topic/artificial-intelligence/feed | 3 | 120 | 30 | 启用 |
| The Decoder | rss | https://the-decoder.com/feed/ | 3 | 60 | 40 | 启用 |
| Simon Willison | rss | https://simonwillison.net/atom/everything/ | 3 | 60 | 30 | 启用 |
| Hacker News 热门 | json | https://hn.algolia.com/api/v1/search?tags=front_page | 3 | 60 | 50 | 启用 |
| 美联储新闻发布 | rss | https://www.federalreserve.gov/feeds/press_all.xml | 1 | 60 | 30 | 启用 |
| 美国证监会公开新闻 | rss | https://www.sec.gov/news/pressreleases.rss | 1 | 60 | 30 | 启用 |
| 中国央行政策发布 | web_list | https://www.pbc.gov.cn/goutongjiaoliu/113456/113469/index.html | 1 | 120 | 30 | 启用 |
| Financial Times | rss | https://www.ft.com/rss/home | 3 | 60 | 40 | 启用 |
| CNBC Finance & Economy | rss | https://search.cnbc.com/rs/search/combinedcms/view.xml?partnerId=wrss01&id=10000664 | 3 | 60 | 40 | 启用 |
| MarketWatch Top Stories | rss | https://feeds.content.dowjones.io/public/rss/mw_topstories | 3 | 60 | 40 | 启用 |
| 华尔街见闻要闻 | web_list | https://wallstreetcn.com/news/global | 3 | 60 | 50 | 启用（2026-12-05 采集器复测 200，5 条） |
| BBC World News | rss | https://feeds.bbci.co.uk/news/world/rss.xml | 3 | 30 | 80 | 启用 |
| BBC 中文 | rss | https://feeds.bbci.co.uk/zhongwen/simp/rss.xml | 3 | 30 | 80 | 启用 |
| The Guardian World | rss | https://www.theguardian.com/world/rss | 3 | 30 | 80 | 启用 |
| Al Jazeera | rss | https://www.aljazeera.com/xml/rss/all.xml | 3 | 30 | 80 | 启用 |
| New York Times World | rss | https://rss.nytimes.com/services/xml/rss/nyt/World.xml | 3 | 30 | 80 | 启用 |
| 联合早报国际 | web_list | https://www.zaobao.com/realtime/world | 3 | 30 | 80 | 启用 |
| Google News World | rss | https://news.google.com/rss/headlines/section/topic/WORLD?hl=en-US&gl=US&ceid=US:en | 3 | 30 | 80 | 启用 |
| 中国政府网政策发布与要闻 | web_list | https://www.gov.cn/yaowen/liebiao/index.htm | 1 | 60 | 60 | 启用（2026-12-05 采集器复测 200，9 条） |
| 国家发改委公开政策页 | web_list | https://www.ndrc.gov.cn/xxgk/zcfb/index.html | 1 | 120 | 40 | 启用 |
| 新华社要闻 | web_list | https://www.news.cn/politics/ | 1 | 30 | 80 | 启用（2026-12-05 采集器复测 200，9 条） |
| 联合早报中国 | web_list | https://www.zaobao.com/realtime/china | 3 | 30 | 80 | 启用 |
| 纽约时报中文网 | rss | https://cn.nytimes.com/rss/ | 3 | 60 | 60 | 启用（偶发 15 秒抓取超时，可重试） |
| 德国之声中文 | rss | https://rss.dw.com/rdf/rss-chi-all | 3 | 60 | 60 | 启用（RSS 1.0 RDF，已支持解析） |
| 端传媒公开内容 | rss | https://theinitium.com/rss/ | 3 | 60 | 60 | 启用（2026-12-05 由 `/newsfeed/` 修正，旧地址 404） |

## 种子更新迁移

已有数据库通过 `schema_migrations` 的 `version 17`（`seed_source_url_corrections`）修正上述两处地址。迁移只更新仍指向旧默认地址的同名种子，可重复执行；不触碰其他种子与用户改名或改地址的记录。新建数据库直接使用 `defaultSourcesSpec()` 中的新地址。