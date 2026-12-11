# MCC 与 MNC 对照表的来源

`countries.csv`（MCC 对 ISO 3166-1 alpha-2）与 `operators.csv`（MCC 加 MNC 对运营商名称）整理自英文维基百科的下列页面，按 [CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/) 授权使用，这两份文件同样按 CC BY-SA 4.0 提供。

| 页面 | 修订号 |
| --- | --- |
| [Mobile country code](https://en.wikipedia.org/w/index.php?title=Mobile_country_code&oldid=1389093154) | 1389093154 |
| [Mobile network codes in ITU region 2xx (Europe)](https://en.wikipedia.org/w/index.php?oldid=1389091319) | 1389091319 |
| [Mobile network codes in ITU region 3xx (North America)](https://en.wikipedia.org/w/index.php?oldid=1378095559) | 1378095559 |
| [Mobile network codes in ITU region 4xx (Asia)](https://en.wikipedia.org/w/index.php?oldid=1386243111) | 1386243111 |
| [Mobile network codes in ITU region 5xx (Oceania)](https://en.wikipedia.org/w/index.php?oldid=1377343289) | 1377343289 |
| [Mobile network codes in ITU region 6xx (Africa)](https://en.wikipedia.org/w/index.php?oldid=1389896517) | 1389896517 |
| [Mobile network codes in ITU region 7xx (South America)](https://en.wikipedia.org/w/index.php?oldid=1385653116) | 1385653116 |

整理方式：

- 国家取「National operators」表的 MCC 与 ISO 3166 两列；几个地区共用一个 MCC 时，取国家栏不是某国属地的那一行，都是属地或都不是时取表里先列出的；ISO 栏不是两位字母的（如 Kosovo、Abkhazia）不收
- 运营商取各区页面表格的 MCC、MNC 与 Brand 列，Brand 为空时取 Operator 列；同一 MCC 加 MNC 有多行时取状态为 Operational 的那行，都不是时取先列出的
- 去掉了引注、模板与链接标记，只留显示文字
