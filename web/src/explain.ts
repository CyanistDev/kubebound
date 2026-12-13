// Plain-language explanations of Kubernetes pod problems, with a next step
//. The raw reason stays available behind "Show details".

interface Explanation { title: string; next: string }

const known: Record<string, Explanation> = {
  ImagePullBackOff: { title: "The image couldn't be downloaded", next: "Check the image name, or ask an admin about registry access." },
  ErrImagePull: { title: "The image couldn't be downloaded", next: "Check the image name, or ask an admin about registry access." },
  CrashLoopBackOff: { title: "The app starts and stops again", next: "Look at Logs for the error the app prints before it stops." },
  Unschedulable: { title: "No room on the cluster right now", next: "It starts when resources free up; ask an admin if it stays like this." },
  OOMKilled: { title: "The app ran out of memory", next: "Choose more memory with Change / upgrade, or ask an admin." },
  CreateContainerConfigError: { title: "A setting or secret is missing", next: "Look at Events for the missing name, then ask the catalog item's owner." },
  Missing: { title: "Parts of the app are missing in the cluster", next: "Someone may have deleted them; Change / upgrade applies the app again." },
};

export function explainProblem(reason?: string): Explanation {
  return (reason && known[reason]) || { title: "Something isn't ready", next: "See Events for details." };
}
