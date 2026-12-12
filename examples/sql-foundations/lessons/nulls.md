# 处理 NULL
NULL 表示缺失信息，不是零或空字符串。用 IS NULL / IS NOT NULL 检查缺失，不能用 = NULL。

例：SELECT name FROM people WHERE score IS NULL;

COUNT(*) 数行，COUNT(score) 只数非 NULL 的 score。