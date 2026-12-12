# SQL COUNT 计数（原创验收材料，CC BY 4.0）

来源：本项目原创测试材料。SQL WHERE 过滤、NULL 空值、COUNT 计数和 LEFT JOIN 连接的练习数据：people(id,name,team_id,score) 有四行 (1,'A',1,80)、(2,'B',1,NULL)、(3,'C',2,60)、(4,'D',NULL,90)。

SQL COUNT(*) 统计行数，结果为 4；COUNT(score) 统计 score 非 NULL 的行，结果为 3。COUNT(team_id) 也为 3。COUNT 不会把 NULL 视为零。WHERE score >= 80 后 COUNT(*) 为 2，因为只保留 A、D。GROUP BY team_id 后，team_id=1 的 COUNT(*) 为 2，而 COUNT(score) 为 1。空输入的 COUNT(*) 返回一行数值 0。过滤、空值、计数和左连接需要使用同一套行数据才能比较。
