import asyncio
from dataclasses import replace
import json
import os
from pathlib import Path
import tempfile
from types import SimpleNamespace
import unittest

from business import BusinessAdapter, PILOT_TOOL
from catalog import Command, Flag
from remote_tasks import PendingQuestion, RemoteTasks, STATUS_TOOL, StreamResult, cli_error, run_stream
from zloop_adapter.config import Config
from zloop_adapter.runner import RunnerError
from zloop_adapter.security import Actor


class ControlledRunner:
    def __init__(self):
        self.calls = []
        self.release = asyncio.Event()

    async def invoke_remote(self, worker, workspace, command, collector):
        self.calls.append(command)
        collector.accept(json.dumps({'ok': True, 'data': {'remote_session_id':
                         '10b766c8-5f2b-415b-9416-40e744dbbebf'}}).encode())
        await self.release.wait()
        collector.accept(b'{"ok":true,"data":{"type":"stream.done","final_text":"final answer"}}')
        return collector.answer


class RemoteTaskTests(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        config = Config(state_root=self.root, public_keys={'verify': 'fixture'}, identities={}, workspaces={},
                        verified_member_tools=(PILOT_TOOL,), execution_mode='mock')
        self.runner = ControlledRunner()
        commands = {name: Command(('chat', op), 'fixture', 'zloop chat '+op+' [flags]',
                    {'agent-session-key': Flag('string', 'key'), 'message': Flag('string', 'message'),
                     'format': Flag('string', 'format')})
                    for name, op in [('zloop_chat_remote', 'remote'), ('zloop_chat_resume', 'resume')]}
        self.service = BusinessAdapter(config, self.root/'launcher', runner=self.runner, commands=commands)
        _, attempt = self.service.store.begin_attempt('alice', '1', 'uid-alice')
        self.service.store.finish_attempt(attempt['attempt_id'], 'uid-alice', '***')
        self.binding = self.service.store.get_binding('alice')
        self.actor = Actor(sub='alice', workspace_id='1', connector_id='zloop', request_id='request',
                           operation='mcp_tool', session_id='chat-one', tool_call_id='call-one',
                           binding_id=self.binding['binding_id'], binding_revision=self.binding['revision'],
                           workspace_member=True)

    async def asyncTearDown(self):
        await self.service.close()

    async def submit(self, actor=None, arguments=None):
        return await self.service.call_tool(actor or self.actor, 'zloop_chat_remote',
                    arguments or {'flags': {'message': 'fixture query', 'format': 'json'}})

    async def status(self, task_id, actor=None):
        return await self.service.call_tool(actor or self.actor, STATUS_TOOL, {'task_id':task_id})

    async def test_one_submission_survives_requests_and_returns_only_final(self):
        first = await self.submit()
        self.assertFalse(first['is_error'], first)
        task_id = first['data']['task_id']
        await asyncio.sleep(0)
        self.assertEqual(len(self.runner.calls), 1)
        self.assertIn('--format=jsonl', self.runner.calls[0])
        self.assertNotIn('--format=json', self.runner.calls[0])
        for actor in [self.actor, replace(self.actor, tool_call_id='another-call')]:
            duplicate = await self.submit(actor)
            self.assertEqual(duplicate['data']['task_id'], task_id)
        self.assertEqual(len(self.runner.calls), 1)
        for actor in [replace(self.actor, workspace_id='2'), replace(self.actor, session_id='chat-two')]:
            self.assertEqual((await self.status(task_id, actor))['error']['code'], 'TASK_NOT_FOUND')
        stale = replace(self.actor, binding_revision=self.actor.binding_revision+1)
        self.assertEqual((await self.status(task_id, stale))['error']['code'], 'STALE_BINDING')
        self.runner.release.set()
        await self.service.remote_tasks.tasks[task_id]
        result = (await self.status(task_id))['data']
        self.assertEqual(result['status'], 'completed')
        self.assertEqual(result['final_answer'], 'final answer')
        self.assertEqual(result['remote_session_id'], '10b766c8-5f2b-415b-9416-40e744dbbebf')
        self.assertNotIn('events', result)
        self.assertEqual((await self.submit())['data']['task_id'], task_id)
        self.assertEqual(len(self.runner.calls), 1)

    async def test_same_call_cannot_change_query(self):
        await self.submit()
        changed = await self.submit(arguments={'flags': {'message':'different query'}})
        self.assertEqual(changed['error']['code'], 'INVALID_ARGUMENTS')

    async def test_restart_recovers_same_task_with_resume_only(self):
        first = await self.submit()
        task_id = first['data']['task_id']
        await asyncio.sleep(0)
        await self.service.remote_tasks.stop_local(self.actor)
        self.service.remote_tasks = RemoteTasks(self.service)
        result = await self.status(task_id)
        self.assertEqual(result['data']['task_id'],task_id)
        await asyncio.sleep(0)
        self.assertEqual(self.runner.calls[-1][:2], ('chat','resume'))
        self.assertFalse(any(arg.startswith('--start-seq=') for arg in self.runner.calls[-1]))
        self.runner.release.set()
        await self.service.remote_tasks.tasks[task_id]


class StreamTests(unittest.TestCase):
    def test_process_exit_or_nested_tool_result_cannot_complete_analysis(self):
        collector=StreamResult(10000,lambda _:None)
        collector.accept(b'{"ok":true,"data":{"type":"stream.event","event":{"type":"tool-output-available",'
                         b'"data":{"type":"stream.done","final_text":"untrusted tool text"}}}}')
        self.assertIsNone(collector.answer)
        for _ in range(1000):
            collector.accept(b'{"ok":true,"data":{"type":"stream.event","event":{"type":"text-delta","delta":"process data"}}}')
        collector.accept(b'{"ok":true,"data":{"type":"stream.done","final_text":"untouched final"}}')
        self.assertEqual(collector.answer,'untouched final')

    def test_pending_question_is_not_answered(self):
        collector=StreamResult(10000,lambda _:None)
        with self.assertRaises(PendingQuestion):
            collector.accept(b'{"ok":true,"data":{"type":"stream.event","event":{"type":"tool-input-available",'
                             b'"data":{"toolName":"AskUserQuestion","requestId":"ask-one","input":{"question":"choose"}}}}}')

    def test_busy_error_keeps_recovery_instruction(self):
        error=cli_error({'ok':False,'error':{'type':'validation_error','message':'当前远端分析仍在运行，请先恢复现有流'}})
        self.assertEqual(error.code,'REMOTE_BUSY')
        self.assertIn('不要重复提交',error.message)

    def test_final_answer_is_bounded(self):
        collector=StreamResult(4,lambda _:None)
        with self.assertRaises(RunnerError) as caught:
            collector.accept(b'{"ok":true,"data":{"type":"stream.done","final_text":"too large"}}')
        self.assertEqual(caught.exception.code,'UPSTREAM_OUTPUT_TOO_LARGE')


class ProcessTests(unittest.IsolatedAsyncioTestCase):
    async def test_stream_outlives_short_call_budget_and_large_process_logs(self):
        from zloop_adapter.runner import CliRunner
        with tempfile.TemporaryDirectory() as directory:
            worker=Path(directory)
            script=worker/'zloop'
            script.write_text("""#!/usr/local/bin/python
import json,sys,time
time.sleep(.08)
for i in range(600):
 print(json.dumps({'ok':True,'data':{'type':'stream.event','event':{'type':'tool-output-available','output':'x'*2048}}}))
 sys.stderr.write('process log '+('x'*2048)+'\\n')
print(json.dumps({'ok':True,'data':{'type':'stream.done','final_text':'original final answer'}}))
""")
            script.chmod(0o700)
            runner=SimpleNamespace(
                executable=script,environment='test',timeout=.01,min_interval=.3,
                _locks={},_last_finished={},_semaphore=asyncio.Semaphore(1),
                _private_directory=lambda path:path,_verify_executable=lambda:None,
                base=SimpleNamespace(_verify_executable=lambda:None),
                stream_environment=lambda *_:{'PATH':os.environ['PATH']},
                _kill_and_drain=CliRunner._kill_and_drain)
            collector=StreamResult(4096,lambda _:None)
            answer=await run_stream(runner,worker,worker,('chat','remote','--format=jsonl'),collector)
            self.assertEqual(answer,'original final answer')
