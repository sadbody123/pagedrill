# SQL LEFT JOIN 左连接（原创验收材料，CC BY 4.0）

来源：本项目原创测试材料。SQL WHERE 过滤、NULL 空值、COUNT 计数和 LEFT JOIN 连接的练习数据：people(id,name,team_id,score) 有四行 (1,'A',1,80)、(2,'B',1,NULL)、(3,'C',2,60)、(4,'D',NULL,90)。teams(id,label) 有 (1,'Red')、(2,'Blue')。

SELECT p.name,t.label FROM people p LEFT JOIN teams t ON p.team_id=t.id 保留所有 people 行，D 的 label 为 NULL。改用 INNER JOIN 会排除 D。LEFT JOIN 后使用 WHERE t.id IS NULL 可查到没有匹配团队的 D。将右表筛选写入 ON 与写入 WHERE 可能不同：WHERE t.label='Red' 会排除 D。不要因为看到 NULL 就把左连接误当内连接。这四份材料共同支持过滤、空值、计数和左连接的具体学习目标。
