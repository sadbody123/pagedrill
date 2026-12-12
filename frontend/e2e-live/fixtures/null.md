# SQL NULL 空值（原创验收材料，CC BY 4.0）

来源：本项目原创测试材料。SQL WHERE 过滤、NULL 空值、COUNT 计数和 LEFT JOIN 连接的练习数据：people(id,name,team_id,score) 有四行 (1,'A',1,80)、(2,'B',1,NULL)、(3,'C',2,60)、(4,'D',NULL,90)。

SQL NULL 表示未知或缺失，不能使用 = NULL 判断。score IS NULL 只匹配 B，team_id IS NULL 只匹配 D。score IS NOT NULL 匹配 A、C、D。任何普通比较涉及 NULL 都得到 UNKNOWN，包括 NULL = NULL；WHERE 会排除 UNKNOWN。NULL 不是数值零或空字符串。理解过滤、空值、计数和左连接时应区分缺失值与实际零分。
