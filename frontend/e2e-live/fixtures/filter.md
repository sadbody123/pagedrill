# SQL WHERE 过滤（原创验收材料，CC BY 4.0）

来源：本项目原创测试材料。SQL WHERE 过滤、NULL 空值、COUNT 计数和 LEFT JOIN 连接的练习数据：people(id,name,team_id,score) 有四行 (1,'A',1,80)、(2,'B',1,NULL)、(3,'C',2,60)、(4,'D',NULL,90)。teams(id,label) 有 (1,'Red')、(2,'Blue')。

SQL WHERE 过滤发生在聚合前。SELECT name FROM people WHERE score >= 80 返回 A 和 D；SELECT name FROM people WHERE team_id = 1 AND score >= 70 只返回 A。WHERE 仅保留条件为 TRUE 的行，FALSE 与 UNKNOWN 都被排除。此材料只讲过滤、空值、计数和左连接，不涵盖 SQL 调优或其他方言。
