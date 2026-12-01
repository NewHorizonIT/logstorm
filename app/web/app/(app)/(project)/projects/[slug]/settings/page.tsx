import { ProjectSettingsContent } from "@/components/settings/project-settings-content";

export default async function ProjectSettingsPage({
  params,
}: {
  params: Promise<{ slug: string }>;
}) {
  const { slug } = await params;
  return <ProjectSettingsContent slug={slug} />;
}
