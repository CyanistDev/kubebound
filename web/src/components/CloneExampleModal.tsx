import { Button, Modal, Stack, TextInput } from "@mantine/core";
import { notifications } from "@mantine/notifications";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { api } from "../api";
import { showError } from "../notify";
import { KEY_NAME_MAX, limitProps } from "../limits";

/** "Use this example": clones it into a published template plus unpublished catalog items, then opens the template.
 *  Mount it with key={example.name} so the name field starts from the example's name. */
export function CloneExampleModal({ example, onClose }: { example: { name: string; displayName: string }; onClose: () => void }) {
  const [name, setName] = useState(example.name);
  const navigate = useNavigate();
  const queryClient = useQueryClient();

  async function clone() {
    try {
      const result = await api.post<{ templateId: string }>(`/admin/examples/${example.name}/clone`, { name });
      await queryClient.invalidateQueries();
      onClose();
      notifications.show({ color: "green", message: "Template published and catalog items created. Publish an item to put it in the catalog." });
      navigate(`/admin/templates/${result.templateId}`);
    } catch (e) {
      showError(e);
    }
  }

  return (
    <Modal opened onClose={onClose} title={`Start from ${example.displayName}`}>
      <Stack>
        <TextInput {...limitProps(name, KEY_NAME_MAX)} label="Name of your template" description="its catalog items are named <name>-<item>" value={name}
          onChange={(e) => setName(e.currentTarget.value)} data-autofocus />
        <Button onClick={clone} disabled={!name}>Create</Button>
      </Stack>
    </Modal>
  );
}
