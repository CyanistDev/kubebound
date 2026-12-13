import { yaml } from "@codemirror/lang-yaml";
import { useComputedColorScheme } from "@mantine/core";
import CodeMirror from "@uiw/react-codemirror";
import { memo } from "react";

// Made once: CodeMirror rebuilds its whole set-up (and parses the text again) whenever these change identity, which
// on every keystroke made typing lag in big templates.
const extensions = [yaml()];
const basicSetup = { lineNumbers: true, foldGutter: true };
const style = { border: "1px solid var(--mantine-color-default-border)", borderRadius: 8, overflow: "hidden", fontSize: 13 };

/** The CodeMirror YAML editor; loaded on demand through YamlEditor (common.tsx), as it is the largest library in the UI. */
function CodeEditor({ value, onChange, readOnly, height }: { value: string; onChange?: (v: string) => void; readOnly?: boolean; height: string }) {
  const scheme = useComputedColorScheme("light");
  return (
    <CodeMirror className="kb-code" theme={scheme} value={value} height={height} extensions={extensions} readOnly={readOnly}
      onChange={onChange} basicSetup={basicSetup} style={style} />
  );
}

export default memo(CodeEditor);
