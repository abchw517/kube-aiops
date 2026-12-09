import type { JavaRuntimeInstances } from "../../api/generated.ts";

export function javaExecutionReason(result: Pick<JavaRuntimeInstances, "executionReason">): string {
  switch (result.executionReason) {
    case "EXECUTION_NOT_CONFIGURED": return "当前范围没有可用的执行通道，请在运行策略配置或重新核验执行器。";
    case "EXECUTION_CLUSTER_UNBOUND": return "所选集群未绑定 Java 运行时执行器，请核对 API 部署中的集群 ID。";
    case "EXECUTION_NAMESPACE_NOT_ALLOWED": return "此命名空间未加入执行器允许范围，请核对 API 部署中的命名空间列表。";
    case "EXECUTION_CLUSTER_ENDPOINT_MISMATCH": return "执行器地址与集群目录中的直连地址不匹配，请核对集群接入和执行器配置。";
    case "EXECUTION_POLICY_DISABLED": return "当前命名空间的会话策略已关闭新诊断。";
    case "EXECUTION_IMAGE_UNAVAILABLE": return "当前范围没有可用于新会话的 Arthas 镜像。请核对生效版本和镜像清单。";
    case "EXECUTION_IMAGE_AUTHENTICATION_REQUIRED": return "当前生效的 Arthas 镜像未登记会话鉴权与到期清理能力。请发布已登记且支持这两项能力的镜像。";
    case "EXECUTION_SAFETY_GATE": return "当前执行通道仅用于恢复历史任务。请在运行策略核验并启用该范围的执行器。";
    case "SESSION_PERMISSION_REQUIRED": return "当前账号缺少该范围的会话读取或创建权限。";
    default: return "请刷新实例，重新核对运行时执行条件。";
  }
}
