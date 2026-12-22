#!/usr/bin/env python3
"""
增量覆盖率测试用例生成器 - Python 实现

依赖:
    pip install requests

环境变量:
    QC_BACKEND_URL: qc-coverage-backend 服务地址
    COVERAGE_03_JSON: 可选，成功生成场景后写入 03_cases_from_coverage.json 的绝对路径
    QC_COVERAGE_CONNECT_RETRIES / QC_COVERAGE_CONNECT_RETRY_SEC: 连通性检查重试
    QC_COVERAGE_TASK_TIMEOUT / QC_COVERAGE_TASK_POLL_SEC: 增量任务等待上限与轮询间隔（秒）
    QC_COVERAGE_SCENARIO_TIMEOUT / QC_COVERAGE_SCENARIO_POLL_SEC: AI 场景等待上限与轮询间隔（秒）
"""

import warnings
# 必须在导入 requests 之前设置警告过滤
warnings.filterwarnings('ignore', message='urllib3 v2 only supports OpenSSL 1.1.1+')
warnings.filterwarnings('ignore', category=Warning, module='urllib3')

import os
import time
import json
from typing import Dict, Any, Optional
import requests

from coverage_unified_json import write_03_cases_from_coverage_json


# ========== 配置 ==========
QC_BACKEND_URL = os.getenv("QC_BACKEND_URL", "http://qc-coverage-backend-dev.halftrust.xyz")
CREATOR = "cursor-skill"


# ========== 连通性检查 ==========
def check_service_connectivity() -> bool:
    """检查 qc-coverage-backend 服务连通性（支持重试，缓解 Agent/CI 偶发网络失败）"""
    print("=" * 80)
    print("服务连通性检查")
    print("=" * 80)
    print(f"目标地址: {QC_BACKEND_URL}")

    max_attempts = max(1, int(os.getenv("QC_COVERAGE_CONNECT_RETRIES", "3")))
    retry_sec = max(0, int(os.getenv("QC_COVERAGE_CONNECT_RETRY_SEC", "5")))
    test_urls = [
        f"{QC_BACKEND_URL}/health",
        f"{QC_BACKEND_URL}/api/v1/deployments/services",
        QC_BACKEND_URL,
    ]

    try:
        for attempt in range(1, max_attempts + 1):
            if attempt > 1:
                print(f"\n↻ 第 {attempt}/{max_attempts} 次连通性检查（间隔 {retry_sec}s）...")
                time.sleep(retry_sec)

            for url in test_urls:
                try:
                    print(f"\n尝试连接: {url}")
                    response = requests.get(url, timeout=5)
                    if response.status_code < 500:
                        print(f"✓ 服务连通")
                        print(f"  - HTTP 状态码: {response.status_code}")
                        print(f"  - 响应时间: {response.elapsed.total_seconds():.2f}s")
                        return True
                except requests.RequestException:
                    continue

        print(f"\n✗ 服务连接失败（已重试 {max_attempts} 次）")
        print(f"\n错误提示：")
        print(f"  无法连接到 qc-coverage-backend 服务")
        print(f"  请检查：")
        print(f"  1. 服务地址是否正确：{QC_BACKEND_URL}")
        print(f"  2. 网络连接是否正常（Cursor Agent 需允许网络权限）")
        print(f"  3. 服务是否正在运行")
        print(f"  4. 防火墙是否阻止访问")
        print(f"\n可选：增加重试  export QC_COVERAGE_CONNECT_RETRIES=5")
        print(f"如需使用其他地址，请设置环境变量：")
        print(f"  export QC_BACKEND_URL=http://your-backend-url:port")
        return False

    except Exception as e:
        print(f"\n✗ 连通性检查异常: {e}")
        return False


# ========== 步骤 1: 获取最新部署信息 ==========
def check_deployment_info(service_name: str) -> Dict[str, Any]:
    """获取服务的最新部署信息"""
    url = f"{QC_BACKEND_URL}/api/v1/deployments/service/{service_name}/latest"
    
    print(f"[步骤 1/7] 查询服务最新部署信息: {service_name}")
    try:
        response = requests.get(url, timeout=10)
        response.raise_for_status()
        result = response.json()
        
        if result.get("code") == 0 and result.get("data"):
            deployment = result["data"]
            print(f"✓ 找到部署信息:")
            print(f"  - 部署ID: {deployment.get('id')}")
            print(f"  - 服务名: {deployment.get('service_name')}")
            print(f"  - 版本: {deployment.get('version')}")
            print(f"  - 语言类型: {'Go' if deployment.get('lan_type') == 0 else 'Java'}")
            return deployment
        else:
            print(f"✗ 未找到部署信息: {result.get('message', '未知错误')}")
            return None
            
    except requests.RequestException as e:
        print(f"✗ 请求失败: {e}")
        return None


# ========== 步骤 2: 检查覆盖率支持 ==========
def check_coverage_support(service_name: str, lan_type: int, deployment: Dict[str, Any]) -> bool:
    """检查服务是否支持覆盖率采集"""
    print(f"\n[步骤 2/7] 检查覆盖率支持")
    
    if lan_type == 1:  # Java 服务
        # Java 服务需要检查 JaCoCo 连通性
        ip = deployment.get("ip")
        port = deployment.get("port")
        
        if not ip or not port:
            print(f"✗ Java 服务缺少 IP 或 Port 信息")
            print(f"  - IP: {ip}")
            print(f"  - Port: {port}")
            return False
        
        url = f"{QC_BACKEND_URL}/api/v1/java-deployment-info/check-connectivity"
        try:
            response = requests.post(
                url,
                json={"ip": ip, "port": port},
                timeout=10
            )
            response.raise_for_status()
            result = response.json()
            
            if result.get("code") == 0 and result.get("data"):
                data = result["data"]
                is_connected = data.get("is_connected", False)
                message = data.get("message", "")
                
                if is_connected:
                    print(f"✓ Java 服务已配置 JaCoCo agent，连通性检查通过")
                    print(f"  - IP: {ip}")
                    print(f"  - Port: {port}")
                    print(f"  - 消息: {message}")
                    if data.get("details"):
                        print(f"  - 详情: {data.get('details')}")
                    return True
                else:
                    print(f"✗ Java 服务 JaCoCo 连通性检查失败")
                    print(f"  - IP: {ip}")
                    print(f"  - Port: {port}")
                    print(f"  - 消息: {message}")
                    return False
            else:
                print(f"✗ Java 连通性检查失败: {result.get('message')}")
                return False
                
        except requests.RequestException as e:
            print(f"✗ JaCoCo 连通性检查失败: {e}")
            return False
    
    else:  # Go 服务 (lan_type == 0)
        # Go 服务需要检查 GOC
        # 根据 virtual_machine 字段判断是否需要分组信息
        virtual_machine = deployment.get("virtual_machine", 0)
        is_virtual = 1 if virtual_machine == 1 else 0
        
        # 构建请求参数
        payload = {
            "server": service_name,
            "env_name": deployment.get("environment", "testing"),  # 从部署信息获取环境
            "virtual": is_virtual
        }
        
        # 如果不是虚拟机部署，需要添加分组信息
        if is_virtual == 0:
            # 云枢部署，需要分组信息
            group_name = deployment.get("group_name", "")
            if not group_name:
                print(f"✗ 云枢部署服务缺少分组信息")
                print(f"  提示：该服务是云枢部署（virtual_machine=0），需要分组信息")
                print(f"  请确认服务部署时是否正确设置了 group_name")
                return False
            payload["group_name"] = group_name
        else:
            # 虚拟机部署，不需要分组信息
            payload["group_name"] = ""
        
        print(f"  部署类型: {'虚拟机部署' if is_virtual == 1 else '云枢部署'}")
        if is_virtual == 0:
            print(f"  分组名称: {payload.get('group_name')}")
        
        url = f"{QC_BACKEND_URL}/api/v1/goc/check"
        try:
            response = requests.post(
                url,
                json=payload,
                timeout=10
            )
            response.raise_for_status()
            result = response.json()
            
            if result.get("code") == 0:
                print(f"✓ Go 服务已注册到 GOC 服务器")
                return True
            else:
                print(f"✗ Go 服务未注册到 GOC: {result.get('message')}")
                return False
                
        except requests.RequestException as e:
            print(f"✗ GOC 检查失败: {e}")
            return False


# ========== 步骤 3: 创建基线版本 ==========
def create_baseline_version(
    service_name: str,
    deployment_id: int,
    baseline: str,
    is_branch: bool = True
) -> bool:
    """在最新部署上设置基线版本"""
    url = f"{QC_BACKEND_URL}/api/v1/baseline/create"
    
    print(f"\n[步骤 3/7] 设置基线版本: {baseline} ({'分支' if is_branch else 'commit'})")
    
    payload = {
        "service_name": service_name,
        "baseline_version": baseline,
        "baseline_deployment_id": deployment_id,
        "created_by": CREATOR,
        "is_active": True
    }
    
    if is_branch:
        payload["baseline_branch"] = baseline
    
    try:
        response = requests.post(url, json=payload, timeout=15)
        response.raise_for_status()
        result = response.json()
        
        if result.get("code") == 0:
            print(f"✓ 基线版本设置成功")
            return True
        else:
            print(f"✗ 基线版本设置失败: {result.get('message')}")
            return False
            
    except requests.RequestException as e:
        print(f"✗ 请求失败: {e}")
        return False


# ========== 步骤 4: 触发增量覆盖率采集 ==========
def trigger_incremental_coverage(
    service_name: str,
    deployment_id: int,
    current_version: str,
    baseline_version: str,
    lan_type: int,
    group_name: str = None,
    environment: str = None
) -> Optional[str]:
    """触发增量覆盖率任务，返回 task_id"""
    url = f"{QC_BACKEND_URL}/api/v1/incremental/collect"
    
    print(f"\n[步骤 4/8] 触发增量覆盖率采集")
    
    payload = {
        "service_name": service_name,
        "current_version": current_version,
        "baseline_version": baseline_version,
        "deployment_id": deployment_id,
        "lan_type": lan_type,
        "creator": CREATOR
    }
    
    # 容器化应用需要传递环境和分组信息
    if environment:
        payload["environment"] = environment
    if group_name:
        payload["group_name"] = group_name
    
    # 打印实际发送的参数（调试用）
    print(f"\n📤 调用增量覆盖率接口:")
    print(f"  URL: {url}")
    print(f"  Payload:")
    for key, value in payload.items():
        print(f"    {key}: {value}")
    
    try:
        response = requests.post(url, json=payload, timeout=30)
        response.raise_for_status()
        result = response.json()
        
        if result.get("code") == 0 and result.get("data"):
            data = result["data"]
            task_id = data.get("task_id")
            status = data.get("status")
            message = data.get("message", "")
            print(f"✓ 增量覆盖率任务已触发")
            print(f"  - Task ID: {task_id}")
            print(f"  - 状态: {status}")
            print(f"  - 说明: {message}")
            return task_id
        else:
            print(f"✗ 触发失败: {result.get('message')}")
            return None
            
    except requests.RequestException as e:
        print(f"✗ 请求失败: {e}")
        return None


# ========== 步骤 5: 轮询任务状态 ==========
def wait_for_task_completion(task_id: str, timeout: Optional[int] = None) -> Optional[int]:
    """轮询等待覆盖率任务完成，返回 coverage_report_id"""
    if timeout is None:
        timeout = int(os.getenv("QC_COVERAGE_TASK_TIMEOUT", "240"))
    url = f"{QC_BACKEND_URL}/api/v1/coverage/manual-task/{task_id}/status"
    poll_interval = max(5, int(os.getenv("QC_COVERAGE_TASK_POLL_SEC", "15")))
    
    print(f"\n[步骤 5/8] 等待覆盖率任务完成")
    print(f"  - 轮询间隔: {poll_interval}s")
    print(f"  - 最长等待: {timeout}s")
    print(f"  - Task ID: {task_id}")
    
    start_time = time.time()
    poll_count = 0
    
    while time.time() - start_time < timeout:
        poll_count += 1
        elapsed = int(time.time() - start_time)
        
        try:
            print(f"\n[轮询 #{poll_count}] 查询任务状态... (已等待 {elapsed}s)")
            response = requests.get(url, timeout=10)
            response.raise_for_status()
            result = response.json()
            
            if result.get("code") == 0 and result.get("data"):
                data = result["data"]
                status = data.get("status")
                coverage_profile_id = data.get("coverage_profile_id")
                coverage_report_id = data.get("coverage_report_id")
                
                print(f"  ├─ 状态: {status}")
                if coverage_profile_id:
                    print(f"  ├─ Coverage Profile ID: {coverage_profile_id}")
                if coverage_report_id:
                    print(f"  └─ Coverage Report ID: {coverage_report_id}")
                
                # 状态说明：
                # pending: 待处理
                # jenkins_processing: Jenkins处理中
                # collecting: 收集中
                # completed: 已完成
                # failed: 失败
                
                if status == "completed":
                    if coverage_report_id:
                        print(f"\n✓ 任务完成！覆盖率报告已生成")
                        print(f"  - Coverage Report ID: {coverage_report_id}")
                        return coverage_report_id
                    else:
                        print(f"\n✗ 任务完成，但缺少 coverage_report_id")
                        print(f"  提示：可能任务未正确生成报告，请检查 Jenkins 任务执行日志")
                        return None
                        
                elif status == "failed":
                    print(f"\n✗ 任务失败")
                    error_msg = data.get("error_message")
                    if error_msg:
                        print(f"  错误信息: {error_msg}")
                    print(f"  提示：请检查 Jenkins 任务执行日志或服务配置")
                    return None
                    
                else:  # pending, jenkins_processing, collecting
                    print(f"  ⏳ 继续等待...")
                    time.sleep(poll_interval)
                    
            else:
                print(f"  ⚠️  查询返回异常: {result.get('message', '未知错误')}")
                if result.get("code") == 404:
                    print(f"  提示：任务不存在，可能 task_id 错误或任务已过期")
                    return None
                time.sleep(poll_interval)
                
        except requests.RequestException as e:
            print(f"  ❌ 网络请求失败: {e}")
            print(f"  ⏳ 等待 {poll_interval}s 后重试...")
            time.sleep(poll_interval)
    
    print(f"\n✗ 等待超时 ({timeout}s)，共轮询 {poll_count} 次")
    print(f"  建议：检查 Jenkins Job 执行状态；或 export QC_COVERAGE_TASK_TIMEOUT=600")
    return None


# ========== 步骤 6: 触发 AI 测试场景生成 ==========
def trigger_scenario_generation(coverage_report_id: int) -> Optional[int]:
    """触发 AI 测试场景分析（异步），使用 coverage_report_id"""
    url = f"{QC_BACKEND_URL}/api/v1/analysis/scenario/generate"
    
    print(f"\n[步骤 6/8] 触发 AI 测试场景生成")
    
    payload = {
        "report_id": coverage_report_id,  # 使用 coverage_report_id
        "creator": CREATOR
    }
    
    try:
        response = requests.post(url, json=payload, timeout=30)
        response.raise_for_status()
        result = response.json()
        
        if result.get("code") == 0 and result.get("data"):
            analysis_id = result["data"].get("analysis_id")
            print(f"✓ AI 场景生成已触发")
            print(f"  - Analysis ID: {analysis_id}")
            print(f"  - Report ID: {coverage_report_id}")
            return analysis_id
        else:
            print(f"✗ 触发失败: {result.get('message')}")
            return None
            
    except requests.RequestException as e:
        print(f"✗ 请求失败: {e}")
        return None


# ========== 步骤 7: 轮询 AI 场景生成状态 ==========
def wait_for_scenario(analysis_id: int, timeout: Optional[int] = None) -> Optional[str]:
    """轮询等待 AI 场景生成完成（轮询间隔可通过环境变量调整）"""
    if timeout is None:
        timeout = int(os.getenv("QC_COVERAGE_SCENARIO_TIMEOUT", "360"))
    url = f"{QC_BACKEND_URL}/api/v1/analysis/scenario/status/{analysis_id}"

    poll_interval = max(5, int(os.getenv("QC_COVERAGE_SCENARIO_POLL_SEC", "25")))
    print(f"\n[步骤 7/8] 等待 AI 场景生成完成")
    print(f"  - 轮询间隔: {poll_interval}s")
    print(f"  - 最长等待: {timeout}s")
    print(f"  - Analysis ID: {analysis_id}")
    
    start_time = time.time()
    poll_count = 0
    
    while time.time() - start_time < timeout:
        poll_count += 1
        elapsed = int(time.time() - start_time)
        
        try:
            print(f"\n[轮询 #{poll_count}] 查询场景生成状态... (已等待 {elapsed}s)")
            
            response = requests.get(url, timeout=10)
            response.raise_for_status()
            result = response.json()
            
            if result.get("code") == 0 and result.get("data"):
                data = result["data"]
                status = data.get("status")
                status_text_map = {0: "pending", 1: "running", 2: "done", 3: "failed"}
                status_text = status_text_map.get(status, "unknown")
                
                print(f"  ├─ 状态: {status_text}")
                print(f"  ├─ 服务: {data.get('service_name', 'N/A')}")
                print(f"  ├─ 当前版本: {data.get('current_version', 'N/A')}")
                print(f"  └─ 基线版本: {data.get('baseline_version', 'N/A')}")
                
                # 0=pending, 1=running, 2=done, 3=failed
                if status == 2:
                    scenarios = data.get("scenarios_content")
                    if scenarios:
                        print(f"\n✓ AI 场景生成完成！")
                        print(f"  - 未覆盖函数数: {data.get('total_uncovered_functions', 'N/A')}")
                        print(f"  - Dify Workflow Run ID: {data.get('dify_workflow_run_id', 'N/A')}")
                        return scenarios
                    else:
                        print(f"\n✗ 场景生成完成，但内容为空")
                        return None
                elif status == 3:
                    error_msg = data.get('error_message', '未知错误')
                    print(f"\n✗ 场景生成失败")
                    print(f"  错误信息: {error_msg}")
                    return None
                else:
                    # status 0 或 1，继续等待
                    if status == 0:
                        print(f"  💤 场景生成任务等待中（pending），继续轮询...")
                    elif status == 1:
                        print(f"  🔄 场景生成任务执行中（running），AI 正在分析代码...")
                    
                    # 等待 25 秒后继续下一次轮询
                    if time.time() - start_time + poll_interval < timeout:
                        print(f"  ⏳ 等待 {poll_interval}s 后进行下一次轮询...")
                        time.sleep(poll_interval)
                    else:
                        remaining = int(timeout - (time.time() - start_time))
                        if remaining > 0:
                            print(f"  ⏳ 剩余时间不足 {poll_interval}s，等待 {remaining}s...")
                            time.sleep(remaining)
            else:
                print(f"  ⚠️  查询返回异常: {result.get('message', '未知错误')}")
                time.sleep(poll_interval)
            
        except requests.RequestException as e:
            print(f"  ❌ 网络请求失败: {e}")
            print(f"  ⏳ 等待 {poll_interval}s 后重试...")
            time.sleep(poll_interval)
    
    print(f"\n✗ 等待超时 ({timeout}s)，共轮询 {poll_count} 次")
    print(f"  建议：检查 Dify/分析服务；或 export QC_COVERAGE_SCENARIO_TIMEOUT=720")
    return None


# ========== 步骤 8: 输出测试场景 ==========
def display_test_scenarios(scenarios_content: str):
    """格式化输出测试场景（仅显示 test_case_texts 纯文本）"""
    print("\n" + "=" * 80)
    print("📋 AI 生成的测试用例")
    print("=" * 80)
    
    try:
        # 清理可能的 Markdown 代码块标记
        import json
        import re
        
        # 移除开头的 ```json 和结尾的 ```
        cleaned_content = re.sub(r'^```json\s*', '', scenarios_content.strip())
        cleaned_content = re.sub(r'\s*```$', '', cleaned_content)
        
        # 尝试解析 JSON 格式
        data = json.loads(cleaned_content)
        
        # 检查是否包含 test_case_texts
        if "test_case_texts" in data and data["test_case_texts"]:
            test_cases = data["test_case_texts"]
            print(f"\n✅ 共生成 {len(test_cases)} 个测试用例\n")
            
            for i, test_case in enumerate(test_cases, 1):
                print("=" * 80)
                print(f"【测试用例 {i}/{len(test_cases)}】")
                print("=" * 80)
                # 将字符串中的 \n 解析为真正的换行符
                formatted_case = test_case.replace('\\n', '\n')
                print(formatted_case)
                print()  # 空行分隔
                
            print("=" * 80)
            print(f"✅ 测试用例生成完成！共 {len(test_cases)} 个用例")
            print("=" * 80)
        else:
            # 如果没有 test_case_texts，显示原始内容
            print("\n⚠️  未找到 test_case_texts 字段，显示原始内容：\n")
            print(scenarios_content)
            print("=" * 80)
    except json.JSONDecodeError as e:
        # 如果不是 JSON 格式，直接输出原始内容
        print(f"\n⚠️  JSON 解析失败: {e}")
        print(f"⚠️  原始内容前100个字符: {scenarios_content[:100]}...\n")
        print(scenarios_content)
        print("=" * 80)


# ========== 主流程 ==========
def generate_incremental_test_cases(
    service_name: str,
    baseline: str,
    is_branch: bool = True,
    env_name: str = None,
    group_name: str = None,
    output_json_path: Optional[str] = None,
) -> bool:
    """
    主流程：生成增量覆盖率测试用例
    
    Args:
        service_name: 服务名称
        baseline: 基线版本（分支名或 commit hash）
        is_branch: 是否为分支（True=分支，False=commit hash）
        env_name: 环境名称（可选，容器化服务需要）
        group_name: 分组名称（可选，容器化 Go 服务需要）
        output_json_path: 可选，写入与 03_test_cases.json Schema 对齐的
            03_cases_from_coverage.json 路径；未传则读取环境变量 COVERAGE_03_JSON
    
    Returns:
        bool: 是否成功生成测试用例
    """
    print("=" * 80)
    print("增量覆盖率测试用例生成器")
    print("=" * 80)
    print(f"服务名: {service_name}")
    print(f"基线版本: {baseline} ({'分支' if is_branch else 'commit'})")
    if env_name:
        print(f"环境: {env_name}")
    if group_name:
        print(f"分组: {group_name}")
    print()
    
    # 前置检查：服务连通性
    if not check_service_connectivity():
        print("\n" + "=" * 80)
        print("✗ 终止：qc-coverage-backend 服务不可达")
        print("=" * 80)
        return False
    print()
    
    # 步骤 1: 获取部署信息
    deployment = check_deployment_info(service_name)
    if not deployment:
        print("\n✗ 终止：未找到部署信息")
        return False
    
    # 自动识别服务类型
    is_virtual_machine = deployment.get("virtual_machine", 0) == 1
    deployment_env = deployment.get("environment", "")
    deployment_group = deployment.get("group_name", "")
    lan_type = deployment["lan_type"]
    
    if is_virtual_machine:
        print(f"✓ 识别为虚拟机部署服务")
    else:
        print(f"✓ 识别为容器化部署服务")
        print(f"  环境: {deployment_env}")
        if deployment_group:
            print(f"  分组: {deployment_group}")
    print()
    
    # 容器化服务的环境和分组匹配验证
    if not is_virtual_machine:
        # 如果用户提供了环境或分组参数，进行验证
        if env_name or group_name:
            if env_name and deployment_env != env_name:
                print(f"\n✗ 终止：环境不匹配")
                print(f"  期望环境: {env_name}")
                print(f"  实际环境: {deployment_env}")
                print(f"  部署ID: {deployment.get('id')}")
                return False
            
            if group_name and deployment_group != group_name:
                print(f"\n✗ 终止：分组不匹配")
                print(f"  期望分组: {group_name}")
                print(f"  实际分组: {deployment_group}")
                print(f"  部署ID: {deployment.get('id')}")
                return False
            
            print(f"✓ 环境/分组匹配验证通过")
        else:
            # 容器化服务但用户未提供参数，自动使用部署信息
            print(f"ℹ️  容器化服务，自动使用部署环境和分组")
            env_name = deployment_env
            group_name = deployment_group if deployment_group else None
        
        if env_name:
            print(f"  使用环境: {env_name}")
        if group_name:
            print(f"  使用分组: {group_name}")
        print()
    
    deployment_id = deployment["id"]
    current_version = deployment["version"]
    lan_type = deployment["lan_type"]
    language = "go" if lan_type == 0 else "java"
    
    # 步骤 2: 检查覆盖率支持
    if not check_coverage_support(service_name, lan_type, deployment):
        print("\n✗ 终止：服务不支持覆盖率采集")
        return False
    
    # 步骤 3: 设置基线版本
    if not create_baseline_version(service_name, deployment_id, baseline, is_branch):
        print("\n✗ 终止：基线版本设置失败")
        return False
    
    # 步骤 4: 触发增量覆盖率任务
    task_id = trigger_incremental_coverage(
        service_name,
        deployment_id,
        current_version,
        baseline,
        lan_type,
        group_name,  # 传递分组信息（容器化应用需要）
        env_name     # 传递环境信息（容器化应用需要）
    )
    if not task_id:
        print("\n✗ 终止：增量覆盖率任务触发失败")
        return False
    
    # 步骤 5: 等待任务完成，获取 coverage_report_id
    coverage_report_id = wait_for_task_completion(task_id)
    if not coverage_report_id:
        print("\n✗ 终止：覆盖率任务失败或超时")
        return False
    
    # 步骤 6: 触发 AI 场景生成（使用 coverage_report_id）
    analysis_id = trigger_scenario_generation(coverage_report_id)
    if not analysis_id:
        print("\n✗ 终止：AI 场景生成触发失败")
        return False
    
    # 步骤 7: 等待场景生成完成
    scenarios = wait_for_scenario(analysis_id)
    if not scenarios:
        print("\n✗ 终止：AI 场景生成失败或超时")
        return False
    
    # 步骤 8: 输出测试场景
    display_test_scenarios(scenarios)

    # 步骤 9: 可选写入 03_cases_from_coverage.json（与 03_test_cases.json 同构，供 case-merger 等下游使用）
    out_json = output_json_path or os.environ.get("COVERAGE_03_JSON") or os.environ.get(
        "COVERAGE_OUTPUT_JSON"
    )
    if out_json:
        meta = {
            "service_name": service_name,
            "baseline": baseline,
            "is_branch": is_branch,
            "coverage_report_id": coverage_report_id,
            "analysis_id": analysis_id,
            "task_id": task_id,
            "language": language,
        }
        try:
            written = write_03_cases_from_coverage_json(out_json, scenarios, meta)
            print("\n" + "=" * 80)
            print(f"✓ 已写入与需求轨对齐的 JSON（供 case-merger / query-generator 消费）")
            print(f"  路径: {written}")
            print("=" * 80)
        except OSError as e:
            print(f"\n⚠️  写入 03_cases_from_coverage.json 失败: {e}")
    
    print("\n" + "=" * 80)
    print("✓ 完成！测试用例已生成")
    print("=" * 80)
    return True


# ========== 批量处理支持 ==========
def generate_batch_test_cases(services_config: list) -> dict:
    """
    批量生成多个服务的增量覆盖率测试用例
    
    Args:
        services_config: 服务配置列表，每个元素包含：
            {
                "service_name": str,        # 服务名称
                "baseline": str,            # 基线版本
                "is_branch": bool,          # 是否为分支（默认 True）
                "env_name": str,            # 环境名称（可选，容器化服务需要）
                "group_name": str           # 分组名称（可选，容器化服务需要）
            }
    
    Returns:
        dict: 汇总结果
            {
                "total": int,               # 总服务数
                "success": int,             # 成功数
                "failed": int,              # 失败数
                "results": [
                    {
                        "service_name": str,
                        "baseline": str,
                        "status": "success" | "failed",
                        "scenarios": str | None,  # 成功时的测试用例
                        "error": str | None,      # 失败时的错误信息
                        "deployment_info": dict   # 部署信息
                    }
                ]
            }
    """
    print("\n" + "=" * 80)
    print("批量生成增量覆盖率测试用例")
    print("=" * 80)
    print(f"待处理服务数: {len(services_config)}\n")
    
    results = {
        "total": len(services_config),
        "success": 0,
        "failed": 0,
        "results": []
    }
    
    for idx, config in enumerate(services_config, 1):
        service_name = config.get("service_name")
        baseline = config.get("baseline")
        is_branch = config.get("is_branch", True)
        env_name = config.get("env_name")
        group_name = config.get("group_name")
        
        print("=" * 80)
        print(f"处理服务 [{idx}/{len(services_config)}]: {service_name}")
        print("=" * 80)
        print(f"基线版本: {baseline} ({'分支' if is_branch else 'commit'})")
        if env_name:
            print(f"环境: {env_name}")
        if group_name:
            print(f"分组: {group_name}")
        print()
        
        result = {
            "service_name": service_name,
            "baseline": baseline,
            "is_branch": is_branch,
            "env_name": env_name,
            "group_name": group_name,
            "status": "failed",
            "scenarios": None,
            "error": None,
            "deployment_info": None
        }
        
        try:
            # 前置检查：服务连通性
            if not check_service_connectivity():
                result["error"] = "qc-coverage-backend 服务不可达"
                results["results"].append(result)
                results["failed"] += 1
                print(f"\n✗ 服务 {service_name} 处理失败: {result['error']}\n")
                continue
            
            # 步骤 1: 获取部署信息
            deployment = check_deployment_info(service_name)
            if not deployment:
                result["error"] = "未找到部署信息"
                results["results"].append(result)
                results["failed"] += 1
                print(f"\n✗ 服务 {service_name} 处理失败: {result['error']}\n")
                continue
            
            # 如果提供了环境和分组信息，进行匹配验证
            if env_name or group_name:
                deployment_env = deployment.get("environment", "")
                deployment_group = deployment.get("group_name", "")

                if env_name and deployment_env != env_name:
                    result["error"] = f"环境不匹配: 期望 {env_name}, 实际 {deployment_env}"
                    result["deployment_info"] = {
                        "deployment_id": deployment.get("id"),
                        "version": deployment.get("version"),
                        "environment": deployment_env,
                        "group_name": deployment_group
                    }
                    results["results"].append(result)
                    results["failed"] += 1
                    print(f"\n✗ 服务 {service_name} 处理失败: {result['error']}\n")
                    continue
                
                if group_name and deployment_group != group_name:
                    result["error"] = f"分组不匹配: 期望 {group_name}, 实际 {deployment_group}"
                    result["deployment_info"] = {
                        "deployment_id": deployment.get("id"),
                        "version": deployment.get("version"),
                        "environment": deployment_env,
                        "group_name": deployment_group
                    }
                    results["results"].append(result)
                    results["failed"] += 1
                    print(f"\n✗ 服务 {service_name} 处理失败: {result['error']}\n")
                    continue
            
            result["deployment_info"] = {
                "deployment_id": deployment.get("id"),
                "version": deployment.get("version"),
                "environment": deployment.get("environment"),
                "lan_type": "Go" if deployment.get("lan_type") == 0 else "Java",
                "virtual_machine": deployment.get("virtual_machine")
            }
            
            deployment_id = deployment["id"]
            current_version = deployment["version"]
            lan_type = deployment["lan_type"]
            
            # 步骤 2: 检查覆盖率支持
            if not check_coverage_support(service_name, lan_type, deployment):
                result["error"] = "服务不支持覆盖率采集"
                results["results"].append(result)
                results["failed"] += 1
                print(f"\n✗ 服务 {service_name} 处理失败: {result['error']}\n")
                continue
            
            # 步骤 3: 设置基线版本
            if not create_baseline_version(service_name, deployment_id, baseline, is_branch):
                result["error"] = "基线版本设置失败"
                results["results"].append(result)
                results["failed"] += 1
                print(f"\n✗ 服务 {service_name} 处理失败: {result['error']}\n")
                continue
            
            # 步骤 4: 触发增量覆盖率任务
            task_id = trigger_incremental_coverage(
                service_name,
                deployment_id,
                current_version,
                baseline,
                lan_type,
                group_name,  # 传递分组信息（容器化应用需要）
                env_name     # 传递环境信息（容器化应用需要）
            )
            if not task_id:
                result["error"] = "增量覆盖率任务触发失败"
                results["results"].append(result)
                results["failed"] += 1
                print(f"\n✗ 服务 {service_name} 处理失败: {result['error']}\n")
                continue
            
            # 步骤 5: 等待任务完成
            coverage_report_id = wait_for_task_completion(task_id)
            if not coverage_report_id:
                result["error"] = "覆盖率任务失败或超时"
                results["results"].append(result)
                results["failed"] += 1
                print(f"\n✗ 服务 {service_name} 处理失败: {result['error']}\n")
                continue
            
            # 步骤 6: 触发 AI 场景生成
            analysis_id = trigger_scenario_generation(coverage_report_id)
            if not analysis_id:
                result["error"] = "AI 场景生成触发失败"
                results["results"].append(result)
                results["failed"] += 1
                print(f"\n✗ 服务 {service_name} 处理失败: {result['error']}\n")
                continue
            
            # 步骤 7: 等待场景生成完成
            scenarios = wait_for_scenario(analysis_id)
            if not scenarios:
                result["error"] = "AI 场景生成失败或超时"
                results["results"].append(result)
                results["failed"] += 1
                print(f"\n✗ 服务 {service_name} 处理失败: {result['error']}\n")
                continue
            
            # 成功
            result["status"] = "success"
            result["scenarios"] = scenarios
            results["results"].append(result)
            results["success"] += 1
            print(f"\n✓ 服务 {service_name} 处理成功！\n")
            
        except Exception as e:
            result["error"] = f"处理异常: {str(e)}"
            results["results"].append(result)
            results["failed"] += 1
            print(f"\n✗ 服务 {service_name} 处理失败: {result['error']}\n")
    
    return results


def display_batch_results(results: dict):
    """显示批量处理结果汇总"""
    print("\n" + "=" * 80)
    print("批量处理结果汇总")
    print("=" * 80)
    print(f"总服务数: {results['total']}")
    print(f"成功: {results['success']} 个")
    print(f"失败: {results['failed']} 个")
    print("=" * 80)
    
    # 显示成功的服务
    success_results = [r for r in results["results"] if r["status"] == "success"]
    if success_results:
        print("\n" + "=" * 80)
        print(f"✓ 成功生成测试用例的服务 ({len(success_results)} 个)")
        print("=" * 80)
        
        for idx, result in enumerate(success_results, 1):
            print(f"\n{'=' * 80}")
            print(f"服务 [{idx}/{len(success_results)}]: {result['service_name']}")
            print(f"{'=' * 80}")
            print(f"基线版本: {result['baseline']} ({'分支' if result['is_branch'] else 'commit'})")
            if result.get("env_name"):
                print(f"环境: {result['env_name']}")
            if result.get("group_name"):
                print(f"分组: {result['group_name']}")
            if result.get("deployment_info"):
                info = result["deployment_info"]
                print(f"部署ID: {info.get('deployment_id')}")
                print(f"当前版本: {info.get('version')}")
                print(f"语言类型: {info.get('lan_type')}")
            
            # 显示测试用例
            display_test_scenarios(result["scenarios"])
    
    # 显示失败的服务
    failed_results = [r for r in results["results"] if r["status"] == "failed"]
    if failed_results:
        print("\n" + "=" * 80)
        print(f"✗ 处理失败的服务 ({len(failed_results)} 个)")
        print("=" * 80)
        
        for idx, result in enumerate(failed_results, 1):
            print(f"\n服务 [{idx}/{len(failed_results)}]: {result['service_name']}")
            print(f"  基线版本: {result['baseline']} ({'分支' if result['is_branch'] else 'commit'})")
            if result.get("env_name"):
                print(f"  环境: {result['env_name']}")
            if result.get("group_name"):
                print(f"  分组: {result['group_name']}")
            if result.get("deployment_info"):
                info = result["deployment_info"]
                print(f"  部署ID: {info.get('deployment_id')}")
                print(f"  当前版本: {info.get('version')}")
            print(f"  错误信息: {result['error']}")
    
    print("\n" + "=" * 80)
    print("✓ 批量处理完成！")
    print("=" * 80)


# ========== 自然语言解析 ==========
def parse_natural_language_input(text: str) -> list:
    """
    解析自然语言输入
    
    支持格式：
    - "为服务 go_cover 生成基于基线 main 的增量覆盖率用例"
    - "为服务 go-cover，环境 testing，分组 dev 生成基于基线 main 的增量覆盖率用例"
    - "go_cover, user-service, order-service 使用 main 分支"
    - "go_cover main, user-service feature/login, order-service main"
    
    Returns:
        list: 服务配置列表
    """
    import re
    
    services_config = []
    
    # 提取基线版本（通用的）
    baseline_patterns = [
        r'(?:基于|使用|基线)\s*["\']?([a-zA-Z0-9/_\-\.]+)["\']?\s*(?:分支|版本|的)?',
        r'baseline\s+["\']?([a-zA-Z0-9/_\-\.]+)["\']?'
    ]
    default_baseline = None
    for pattern in baseline_patterns:
        baseline_match = re.search(pattern, text)
        if baseline_match:
            default_baseline = baseline_match.group(1)
            break
    
    if not default_baseline:
        default_baseline = "main"
    
    # 判断是否为分支
    is_commit = 'commit' in text.lower() or re.match(r'^[0-9a-f]{7,40}$', default_baseline)
    default_is_branch = not is_commit
    
    # 按逗号或顿号分割多个服务配置
    service_parts = re.split(r'[,，、；;]\s*(?=(?:为)?服务|(?:[a-zA-Z0-9_\-]+(?:\s+[a-zA-Z0-9/_\-\.]+)?))', text)
    
    for part in service_parts:
        if not part.strip():
            continue
        
        # 模式1: "为服务 XXX，环境 YYY，分组 ZZZ 生成基于基线 AAA..."
        detailed_pattern = r'(?:为)?服务\s+([a-zA-Z0-9_\-]+)(?:[，,]\s*环境\s+([a-zA-Z0-9_\-]+))?(?:[，,]\s*分组\s+([a-zA-Z0-9_\-]+))?'
        detailed_match = re.search(detailed_pattern, part)
        
        if detailed_match:
            service_name = detailed_match.group(1)
            env_name = detailed_match.group(2) if detailed_match.group(2) else None
            group_name = detailed_match.group(3) if detailed_match.group(3) else None
            
            # 尝试从当前部分提取基线
            local_baseline = default_baseline
            for pattern in baseline_patterns:
                local_match = re.search(pattern, part)
                if local_match:
                    local_baseline = local_match.group(1)
                    break
            
            is_branch = not re.match(r'^[0-9a-f]{7,40}$', local_baseline)
            
            services_config.append({
                "service_name": service_name,
                "baseline": local_baseline,
                "is_branch": is_branch,
                "env_name": env_name,
                "group_name": group_name
            })
            continue
        
        # 模式2: "服务名 基线版本" 格式（如：go_cover main, user-service feature/login）
        service_baseline_pattern = r'([a-zA-Z0-9_\-]+)\s+([a-zA-Z0-9/_\-\.]+)'
        matches = re.findall(service_baseline_pattern, part)
        
        if matches:
            for service_name, baseline in matches:
                # 跳过一些常见的非服务名关键词
                if service_name.lower() in ['使用', '基于', '生成', '测试', '用例', 'for', 'and', 'with', 'use', 
                                            '环境', '分组', 'environment', 'group', 'baseline']:
                    continue
                
                is_branch = not re.match(r'^[0-9a-f]{7,40}$', baseline)
                
                # 检查是否已存在（避免重复）
                if not any(s['service_name'] == service_name for s in services_config):
                    services_config.append({
                        "service_name": service_name,
                        "baseline": baseline,
                        "is_branch": is_branch,
                        "env_name": None,
                        "group_name": None
                    })
            continue
        
        # 模式3: 只有服务名列表（如：go_cover, user-service, order-service）
        # 提取所有可能的服务名
        service_pattern = r'([a-zA-Z0-9_\-]+)'
        potential_services = re.findall(service_pattern, part)
        
        # 过滤关键词
        keywords = ['为', '和', '与', '及', '使用', '基于', '生成', '测试', '用例', '分支', '版本', 
                   '环境', '分组', '基线', '增量', '覆盖率',
                   'for', 'and', 'with', 'use', 'main', 'master', 'develop', 'feature', 'release',
                   'commit', 'branch', 'version', 'baseline', 'environment', 'group', 'testing',
                   'production', 'dev', 'staging']
        
        for service_name in potential_services:
            if service_name.lower() not in keywords and len(service_name) > 2:
                # 检查是否已存在（避免重复）
                if not any(s['service_name'] == service_name for s in services_config):
                    services_config.append({
                        "service_name": service_name,
                        "baseline": default_baseline,
                        "is_branch": default_is_branch,
                        "env_name": None,
                        "group_name": None
                    })
    
    return services_config


# ========== 交互式批量输入 ==========
def interactive_batch_input() -> list:
    """
    交互式批量输入服务信息
    支持多行输入、分号分隔、自然语言
    
    Returns:
        list: 服务配置列表
    """
    print("\n" + "=" * 80)
    print("交互式批量输入模式")
    print("=" * 80)
    print("支持三种输入方式：")
    print()
    print("【方式1】结构化输入（精确控制）")
    print("  格式: <服务名> <基线版本> [是否分支] [环境] [分组]")
    print("  示例: go_cover main true")
    print("        user-service main true testing backend-services")
    print()
    print("【方式2】自然语言输入（最简单）✨")
    print("  示例: go_cover, user-service, order-service 使用 main 分支")
    print("        为 go_cover 和 user-service 生成基于 main 的测试用例")
    print("        go_cover main, user-service feature/login, order-service main")
    print()
    print("【方式3】混合输入")
    print("  可以多行输入，每行一个服务")
    print("  或用分号分隔: go_cover main true; user-service main true")
    print()
    print("输入空行结束")
    print("=" * 80)
    print()
    
    services_config = []
    input_lines = []
    
    print("请输入服务信息:")
    
    # 读取输入
    while True:
        line = input().strip()
        if not line:
            if input_lines:
                break
            else:
                continue
        input_lines.append(line)
    
    if not input_lines:
        print("未输入任何服务信息")
        return []
    
    # 合并所有行
    full_input = ' '.join(input_lines)
    
    # 判断输入类型
    # 如果包含中文或常见自然语言关键词，尝试自然语言解析
    is_natural_language = (
        any(char >= '\u4e00' and char <= '\u9fff' for char in full_input) or
        any(keyword in full_input.lower() for keyword in ['for', 'and', 'with', 'use', '使用', '基于', '生成', '为', '和'])
    )
    
    if is_natural_language:
        print("\n检测到自然语言输入，正在解析...")
        services_config = parse_natural_language_input(full_input)
    
    # 如果自然语言解析失败或未检测到，使用结构化解析
    if not services_config:
        # 按分号分割
        service_entries = [s.strip() for s in full_input.split(';') if s.strip()]
        
        # 解析每个服务
        for entry in service_entries:
            parts = entry.split()
            
            if len(parts) < 2:
                print(f"⚠️  跳过无效输入: {entry}")
                continue
            
            service_name = parts[0]
            baseline = parts[1]
            is_branch = True if len(parts) < 3 else parts[2].lower() == "true"
            env_name = parts[3] if len(parts) > 3 else None
            group_name = parts[4] if len(parts) > 4 else None
            
            config = {
                "service_name": service_name,
                "baseline": baseline,
                "is_branch": is_branch,
                "env_name": env_name,
                "group_name": group_name
            }
            services_config.append(config)
    
    if not services_config:
        print("没有有效的服务配置")
        return []
    
    # 显示配置摘要
    print("\n" + "=" * 80)
    print("配置摘要")
    print("=" * 80)
    for idx, config in enumerate(services_config, 1):
        info = f"{idx}. {config['service_name']} - {config['baseline']} ({'分支' if config['is_branch'] else 'commit'})"
        if config.get('env_name'):
            info += f" - 环境: {config['env_name']}"
        if config.get('group_name'):
            info += f" - 分组: {config['group_name']}"
        print(info)
    print("=" * 80)
    
    # 确认
    confirm = input("\n确认执行? (y/n, 默认: y): ").strip().lower()
    if confirm == 'n':
        print("已取消")
        return []
    
    return services_config


# ========== 命令行入口 ==========
if __name__ == "__main__":
    import sys
    
    # 检查是否为交互式模式
    if len(sys.argv) == 2 and sys.argv[1] in ['-i', '--interactive', 'interactive']:
        # 交互式批量输入模式
        services_config = interactive_batch_input()
        if not services_config:
            sys.exit(0)
        
        results = generate_batch_test_cases(services_config)
        display_batch_results(results)
        sys.exit(0 if results["failed"] == 0 else 1)
    
    # 批量模式：读取 JSON 配置文件
    elif len(sys.argv) >= 2 and sys.argv[1].endswith('.json'):
        import json
        config_file = sys.argv[1]
        
        try:
            with open(config_file, 'r', encoding='utf-8') as f:
                services_config = json.load(f)
            
            if not isinstance(services_config, list):
                print("错误: JSON 配置文件必须是数组格式")
                print("示例格式见 SKILL.md")
                sys.exit(1)
            
            results = generate_batch_test_cases(services_config)
            display_batch_results(results)
            
            sys.exit(0 if results["failed"] == 0 else 1)
            
        except FileNotFoundError:
            print(f"错误: 配置文件不存在: {config_file}")
            sys.exit(1)
        except json.JSONDecodeError as e:
            print(f"错误: JSON 格式错误: {e}")
            sys.exit(1)
    
    # 单服务模式：命令行参数
    elif len(sys.argv) >= 3:
        service_name = sys.argv[1]
        baseline = sys.argv[2]
        is_branch = sys.argv[3].lower() == "true" if len(sys.argv) > 3 else True
        env_name = sys.argv[4] if len(sys.argv) > 4 else None
        group_name = sys.argv[5] if len(sys.argv) > 5 else None
        
        success = generate_incremental_test_cases(
            service_name, 
            baseline, 
            is_branch,
            env_name,
            group_name
        )
        sys.exit(0 if success else 1)
    
    # 显示帮助信息
    else:
        print("增量覆盖率测试用例生成器")
        print("=" * 80)
        print("\n用法:")
        print("  1. 单服务模式 - 虚拟机部署:")
        print("     python implementation.py <service_name> <baseline> [is_branch]")
        print()
        print("  2. 单服务模式 - 容器化部署:")
        print("     python implementation.py <service_name> <baseline> <is_branch> <env_name> [group_name]")
        print()
        print("  3. 批量模式 - JSON 配置:")
        print("     python implementation.py <config.json>")
        print()
        print("  4. 批量模式 - 交互式输入:")
        print("     python implementation.py -i")
        print("     python implementation.py --interactive")
        print()
        print("示例:")
        print("  # 虚拟机部署的 Go 服务（自动识别服务类型）")
        print("  python implementation.py go_cover main true")
        print()
        print("  # 容器化部署的 Go 服务（可省略环境和分组，自动使用部署信息）")
        print("  python implementation.py user-service main true")
        print()
        print("  # 容器化部署的服务（明确指定环境和分组）")
        print("  python implementation.py user-service main true testing backend-services")
        print()
        print("  # 批量处理 - JSON 文件")
        print("  python implementation.py services_config.json")
        print()
        print("  # 批量处理 - 交互式输入（支持多行或分号分隔）")
        print("  python implementation.py -i")
        print()
        print("批量配置文件格式:")
        print("""  [
    {
      "service_name": "go_cover",
      "baseline": "main",
      "is_branch": true
    },
    {
      "service_name": "user-service",
      "baseline": "main",
      "is_branch": true,
      "env_name": "testing",
      "group_name": "backend-services"
    }
  ]""")
        print()
        print("参数说明:")
        print("  service_name  - 服务名称（必填）")
        print("  baseline      - 基线版本，分支名或 commit hash（必填）")
        print("  is_branch     - 是否为分支，true 或 false（可选，默认 true）")
        print("  env_name      - 环境名称（可选，容器化服务可自动识别）")
        print("  group_name    - 分组名称（可选，容器化服务可自动识别）")
        print()
        print("新特性:")
        print("  ✨ 自动识别虚拟机/容器化服务类型")
        print("  ✨ 容器化服务自动使用部署环境和分组")
        print("  ✨ 交互式批量输入，支持自然语言")
        print()
        print("交互式输入示例:")
        print("  方式1 - 结构化输入:")
        print("    go_cover main true")
        print("    user-service main true")
        print()
        print("  方式2 - 自然语言输入:")
        print("    go_cover, user-service, order-service 使用 main 分支")
        print("    为 go_cover 和 user-service 生成基于 main 的测试用例")
        print()
        print("  方式3 - 分号分隔:")
        print("    go_cover main true; user-service main true")
        print()
        print("详细说明请查看 SKILL.md")
        sys.exit(1)
