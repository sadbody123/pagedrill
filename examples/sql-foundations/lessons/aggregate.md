# 聚合结果
GROUP BY 将记录分组；COUNT(*) 计算每组行数，COUNT(score) 忽略缺失分数。SUM 和 AVG 同样忽略 NULL。

例：SELECT team_id, COUNT(*) FROM people GROUP BY team_id;

不要返回既未分组又未聚合的列：它通常不能表达稳定的业务含义。