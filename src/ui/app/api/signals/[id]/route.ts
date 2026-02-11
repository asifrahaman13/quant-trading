import { NextRequest, NextResponse } from 'next/server';

const CHART_SERVER_URL = process.env.NEXT_PUBLIC_CHART_SERVER_URL || 'http://localhost:4000';

export async function DELETE(
  request: NextRequest,
  { params }: { params: Promise<{ id: string }> }
) {
  try {
    const { id: signalId } = await params;

    if (!signalId) {
      return NextResponse.json(
        { success: false, message: 'Signal ID is required' },
        { status: 400 }
      );
    }

    const response = await fetch(`${CHART_SERVER_URL}/api/signals/${signalId}`, {
      method: 'DELETE',
      headers: {
        'Content-Type': 'application/json',
      },
    });

    if (!response.ok) {
      if (response.status === 404) {
        return NextResponse.json(
          { success: false, message: 'Signal not found' },
          { status: 404 }
        );
      }
      throw new Error(`Chart server responded with status: ${response.status}`);
    }

    const result = await response.json();
    return NextResponse.json(result);

  } catch (error) {
    console.error('Failed to delete signal:', error);
    return NextResponse.json(
      {
        success: false,
        message: `Failed to connect to chart server at ${CHART_SERVER_URL}. Make sure it's running.`
      },
      { status: 500 }
    );
  }
}