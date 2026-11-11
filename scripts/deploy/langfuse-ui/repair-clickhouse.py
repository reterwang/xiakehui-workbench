"""本次 ClickHouse 内存超限的一次性修复记录；已有备份时拒绝重放。"""
import pathlib,json,subprocess,os,socket
assert socket.gethostname().split('.')[0] == 'tjtx168-24-143'
r=pathlib.Path('/home/work/apps/weknora-langfuse-20261110');t=r/'language-20261111'
p=r/'compose.json';d=json.loads(p.read_text());b=t/'compose.before-clickhouse.json';assert not b.exists();b.write_text(p.read_text());os.chmod(b,0o600)
xml=r/'clickhouse-limits.xml';backup=t/'clickhouse.before.xml';backup.write_text(xml.read_text())
s=xml.read_text().replace('<max_server_memory_usage>805306368</max_server_memory_usage>','<max_server_memory_usage>1610612736</max_server_memory_usage>').replace('<max_thread_pool_size>128</max_thread_pool_size>','<max_thread_pool_size>512</max_thread_pool_size>')
# 一次只运行较少合并，降低宽表 merge 内存峰值，同时满足默认空闲任务阈值。
s=s.replace('</clickhouse>','<merge_tree><number_of_free_entries_in_pool_to_lower_max_size_of_merge>2</number_of_free_entries_in_pool_to_lower_max_size_of_merge><number_of_free_entries_in_pool_to_execute_mutation>2</number_of_free_entries_in_pool_to_execute_mutation><number_of_free_entries_in_pool_to_execute_optimize_entire_partition>2</number_of_free_entries_in_pool_to_execute_optimize_entire_partition></merge_tree></clickhouse>')
s=s.replace('<background_pool_size>16</background_pool_size>','<background_pool_size>2</background_pool_size>')
xml.write_text(s);os.chmod(xml,0o644)
d['services']['clickhouse']['mem_limit']='2048m';p.write_text(json.dumps(d,indent=2))
subprocess.run(['docker','compose','--progress','plain','-p','weknora-observe','-f',str(p),'up','-d','--no-deps','--no-build','--pull','never','clickhouse'],check=True)
print('ClickHouse dedicated memory and thread capacity adjusted; data volume retained.')
