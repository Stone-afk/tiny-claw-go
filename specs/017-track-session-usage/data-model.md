# 计量数据与更新规则

以下名称用于界定数据含义。单次读数可以直接输出，无需保存全部明细。

| 字段 | 约束 |
|---|---|
| `Message.Usage` | 可空的 `*schema.Usage`，JSON 键 `usage`，为空时省略。发布后只读。 |
| `Usage.PromptTokens` | 输入数，非负 int64。与输出至少一项为正才构造用量。 |
| `Usage.CompletionTokens` | 输出数，非负 int64。负值组合视作用量无效，保留原回复。 |
| `Rate.Input` | 每百万输入 Token 的教学价 0.15 CNY。 |
| `Rate.Output` | 每百万输出 Token 的教学价 0.15 CNY。 |
| `Call.Latency` | 每次下游调用的非负时长，保留足够精度区分短请求，不以固定毫秒判定。 |
| `Call.Status` | 请求失败、缺用量、缺报价、已估价四者之一，按此优先级判定。 |
| `Totals.PromptTokens` | 仅累加本会话成功且有效的输入数。 |
| `Totals.CompletionTokens` | 与输入在同一写锁下更新。 |
| `Totals.CNY` | 已报价部分的累计估算金额，使用完整精度，缺报价不增加金额。 |
| `Totals.Unpriced` | 表示存在缺报价的有效记录，后续有报价时仍保留标识。 |

新会话从零开始。读取合计返回同一时点的值副本。无会话时仍返回原结果并能测时。缺失用量仅在计量输出中标记，跳过 `RecordUsage`，终端汇总需说明已知范围。
