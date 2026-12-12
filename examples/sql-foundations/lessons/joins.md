# 连接表
JOIN 的 ON 条件描述两张表的关联。INNER JOIN 只保留能匹配的行。LEFT JOIN 保留左表所有行，没有匹配的右侧列为 NULL。

例：SELECT p.name, t.label FROM people p LEFT JOIN teams t ON p.team_id = t.id;

右表条件写进 WHERE 可能丢掉 LEFT JOIN 产生的 NULL 行。检查重复键是否会扩张结果。