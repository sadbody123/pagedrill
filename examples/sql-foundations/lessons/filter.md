# 过滤记录
SELECT 决定返回哪些列，WHERE 决定保留哪些记录。AND 要求两个条件同时成立。先确定每一行代表什么，再写条件。

例：SELECT name FROM people WHERE score >= 80 AND team_id = 1;

边界：>= 包含边界值，> 不包含。没有 ORDER BY 时不要依赖显示顺序。