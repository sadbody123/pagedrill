# 筛选分组
WHERE 在聚合之前筛选记录，HAVING 在聚合之后筛选分组。先想清楚条件约束单条记录还是整组统计。

例：SELECT team_id, COUNT(*) FROM people GROUP BY team_id HAVING COUNT(*) >= 2;

COUNT(score) 和 COUNT(*) 在存在缺失分数时不同。