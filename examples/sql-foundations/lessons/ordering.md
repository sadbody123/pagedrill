# 排序与并列
ORDER BY 指定结果顺序。分数相同时用唯一 id 作第二排序条件，才能得到稳定的前 N 名。

例：SELECT name FROM people WHERE score IS NOT NULL ORDER BY score DESC, id ASC LIMIT 3;

LIMIT 没有 ORDER BY 时不代表最高、最低或最早。